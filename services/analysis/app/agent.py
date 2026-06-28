"""LiveKit-driven call transcription agent (production path).

Discovers active call rooms via LiveKit webhooks (room name == session_id),
joins each as a hidden participant, runs pluggable STT over every participant's
audio, and posts transcript segments to the Go control plane ingest API with
speaker_id = the participant identity (an account UUID, no PII).

Real-audio transcription needs a running LiveKit server with live participants.
For local end-to-end testing without audio, use app.simulate instead.

LiveKit/numpy are imported lazily inside handlers so the module (and the unit
tests for stt/ingest) load without those heavy deps installed.
"""
from __future__ import annotations

import asyncio
import logging
import time

from fastapi import FastAPI, Request, Response

from fastapi import HTTPException

from . import config
from . import moderation as mod_mod
from . import stt as stt_mod
from .ingest import IngestClient

logging.basicConfig(level=logging.INFO)
log = logging.getLogger("analysis.agent")

cfg = config.load()
app = FastAPI(title="Hear Me Out Analysis Agent")

# Self-hosted moderation engine (mock | presidio | llm), built lazily on first use
# so the heavy engines load only when selected.
_moderator: mod_mod.ModerationEngine | None = None


def _get_moderator() -> mod_mod.ModerationEngine:
    global _moderator
    if _moderator is None:
        _moderator = mod_mod.build(cfg.moderation_engine)
    return _moderator

# Rooms we're already transcribing (avoid duplicate joiners).
_active_rooms: set[str] = set()

# Window of audio (seconds) per STT pass.
_WINDOW_SEC = 5
_TARGET_SR = 16000


@app.get("/healthz")
def healthz() -> dict[str, str]:
    return {
        "status": "ok",
        "stt": cfg.stt_engine,
        "moderation": cfg.moderation_engine,
        "control_plane": cfg.control_plane_url,
    }


@app.post("/moderate")
async def moderate(request: Request) -> dict:
    """Classify one piece of text in our own infra and return a verdict.

    Authenticated by the shared analysis-plane token (same as ingest). The Go
    server's safety.LocalScanner calls this; the response matches safety.Verdict.
    """
    if cfg.ingest_token:
        got = request.headers.get("Authorization", "").removeprefix("Bearer ")
        if got != cfg.ingest_token:
            raise HTTPException(status_code=401, detail="invalid service token")
    body = await request.json()
    text = (body or {}).get("text", "")
    lang = (body or {}).get("lang")
    # Recent conversation window (oldest first) so the model catches intent / PII
    # that spans messages. Strings only; bounded defensively.
    context = [c for c in (body or {}).get("context", []) if isinstance(c, str)][-50:]
    if not isinstance(text, str) or not text.strip():
        raise HTTPException(status_code=400, detail="text required")
    # scan() is blocking (the LLM HTTP call). Offload it to a thread so it never
    # blocks the event loop — that's what lets one worker serve many concurrent
    # /moderate requests. (The LLM serialises inference per its parallelism; the
    # queue + replicas absorb the rest.)
    verdict = await asyncio.to_thread(_get_moderator().scan, text, context, lang)
    return verdict.to_dict()


@app.post("/webhooks/livekit")
async def livekit_webhook(request: Request):
    """Receive LiveKit webhooks; spawn a transcriber when a call room starts."""
    from livekit import api

    body = await request.body()
    auth = request.headers.get("Authorization", "")
    try:
        receiver = api.WebhookReceiver(api.TokenVerifier(cfg.livekit_api_key, cfg.livekit_api_secret))
        event = receiver.receive(body.decode(), auth)
    except Exception as e:  # noqa: BLE001 - reject anything we can't verify
        log.warning("rejected webhook: %s", e)
        return Response(status_code=401)

    if event.event == "room_started" and event.room and event.room.name:
        room = event.room.name
        if room not in _active_rooms:
            _active_rooms.add(room)
            asyncio.create_task(_transcribe_room(room))
    return {"ok": True}


async def _transcribe_room(session_id: str) -> None:
    from livekit import api, rtc

    log.info("joining room %s for transcription", session_id)
    token = (
        api.AccessToken(cfg.livekit_api_key, cfg.livekit_api_secret)
        .with_identity(f"analysis-{session_id}")
        .with_name("transcriber")
        .with_grants(
            api.VideoGrants(room_join=True, room=session_id, can_subscribe=True, can_publish=False, hidden=True)
        )
        .to_jwt()
    )

    room = rtc.Room()
    started = time.monotonic()
    engine = stt_mod.build(cfg.stt_engine, model=cfg.whisper_model, device=cfg.whisper_device, lang=cfg.default_lang)
    client = IngestClient(cfg.control_plane_url, cfg.ingest_token)

    @room.on("track_subscribed")
    def _on_track(track, publication, participant):  # noqa: ANN001
        if track.kind == rtc.TrackKind.KIND_AUDIO:
            asyncio.create_task(_read_audio(track, participant, session_id, engine, client, started))

    try:
        await room.connect(cfg.livekit_url, token)
        # Stay until everyone leaves (with a small grace period at the start).
        while len(room.remote_participants) > 0 or time.monotonic() - started < 5:
            await asyncio.sleep(2)
    finally:
        await room.disconnect()
        client.close()
        _active_rooms.discard(session_id)
        log.info("left room %s", session_id)


async def _read_audio(track, participant, session_id, engine, client, started) -> None:  # noqa: ANN001
    from livekit import rtc
    import numpy as np

    # Request 16 kHz mono — LiveKit resamples in the SDK (tracks are 48 kHz by
    # default), so frames arrive at exactly the rate Whisper wants and the window
    # math below is correct.
    stream = rtc.AudioStream(track, sample_rate=_TARGET_SR, num_channels=1)
    buf: list = []
    samples_buffered = 0
    async for ev in stream:
        frame = ev.frame
        chunk = np.frombuffer(frame.data, dtype=np.int16).astype("float32") / 32768.0
        buf.append(chunk)
        samples_buffered += len(chunk)
        if samples_buffered < _TARGET_SR * _WINDOW_SEC:
            continue
        audio = np.concatenate(buf)
        buf, samples_buffered = [], 0
        offset_ms = int((time.monotonic() - started) * 1000)
        for tr in engine.transcribe(audio, _TARGET_SR):
            if not tr.text.strip():
                continue
            try:
                client.post_segment(
                    session_id,
                    tr.text,
                    speaker_id=participant.identity,
                    lang=tr.lang,
                    start_ms=tr.start_ms if tr.start_ms is not None else offset_ms,
                    end_ms=tr.end_ms,
                )
            except Exception as e:  # noqa: BLE001 - best-effort, never crash the call
                log.warning("ingest failed for room %s: %s", session_id, e)
