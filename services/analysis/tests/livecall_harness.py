"""Real-call STT acceptance: publish a real speech WAV into a LiveKit room, run
the agent's transcription path against the live track, verify the transcript.

Run in the whisper image, on the hearmeout network, WAVs mounted at /audio:

  docker run --rm --network hearmeout_default -v <repo>/services/analysis/tests/audio:/audio \
    -e PYTHONPATH=/app -e LIVEKIT_URL=ws://livekit:7880 \
    -e LIVEKIT_API_KEY=devkey -e LIVEKIT_API_SECRET=devsecret0000000000000000000000000000 \
    hearmeout-analysis:whisper python3 /app/tests/livecall_harness.py phrase2.wav
"""
import asyncio
import os
import sys
import wave

import numpy as np
from livekit import api, rtc

from app.stt import WhisperSTT

URL = os.environ["LIVEKIT_URL"]
KEY = os.environ["LIVEKIT_API_KEY"]
SECRET = os.environ["LIVEKIT_API_SECRET"]
ROOM = "stt-accept-test"
SR = 16000


def token(identity, publish):
    grants = api.VideoGrants(
        room_join=True, room=ROOM, can_publish=publish, can_subscribe=not publish
    )
    return (
        api.AccessToken(KEY, SECRET).with_identity(identity).with_grants(grants).to_jwt()
    )


async def publisher(wav_path, ready):
    with wave.open(wav_path, "rb") as w:
        sr = w.getframerate()
        pcm = np.frombuffer(w.readframes(w.getnframes()), dtype=np.int16)
    room = rtc.Room()
    await room.connect(URL, token("speaker", True))
    source = rtc.AudioSource(sr, 1)
    track = rtc.LocalAudioTrack.create_audio_track("speech", source)
    await room.local_participant.publish_track(
        track, rtc.TrackPublishOptions(source=rtc.TrackSource.SOURCE_MICROPHONE)
    )
    ready.set()  # room + track exist; the agent can join now
    await asyncio.sleep(2.0)  # give the agent a moment to subscribe before we speak
    # Push in 100 ms chunks; capture_frame paces to real time via the source queue.
    chunk = sr // 10
    for i in range(0, len(pcm), chunk):
        seg = pcm[i : i + chunk]
        await source.capture_frame(rtc.AudioFrame(seg.tobytes(), sr, 1, len(seg)))
    await asyncio.sleep(1.5)  # let the tail flush to the subscriber
    await room.disconnect()


async def subscriber(result):
    stt = WhisperSTT(model_size="small", device="cpu")
    room = rtc.Room()
    buf, got = [], []

    @room.on("track_subscribed")
    def _on(track, pub, participant):
        if track.kind == rtc.TrackKind.KIND_AUDIO:
            asyncio.create_task(_read(track))

    async def _read(track):
        stream = rtc.AudioStream(track, sample_rate=SR, num_channels=1)
        async for ev in stream:
            buf.append(np.frombuffer(ev.frame.data, dtype=np.int16))

    await room.connect(URL, token("agent", False))
    # Collect ~8 s of audio, then transcribe what we captured from the live track.
    await asyncio.sleep(8)
    await room.disconnect()
    if buf:
        audio = np.concatenate(buf)
        for tr in stt.transcribe(audio, SR):
            got.append(tr.text)
    result.append(" ".join(got))


async def main(wav):
    # Pre-create the room with a long empty-timeout so it doesn't vanish during
    # the join race.
    lk = api.LiveKitAPI(URL.replace("ws://", "http://").replace("wss://", "https://"), KEY, SECRET)
    try:
        await lk.room.create_room(api.CreateRoomRequest(name=ROOM, empty_timeout=300))
    finally:
        await lk.aclose()

    # Publisher (the "caller") joins first and publishes; then the agent joins —
    # matching production order (participant -> room exists -> agent subscribes).
    ready = asyncio.Event()
    result = []
    pub = asyncio.create_task(publisher(f"/audio/{wav}", ready))
    await ready.wait()
    sub = asyncio.create_task(subscriber(result))
    await asyncio.gather(pub, sub)
    text = (result[0] if result else "").strip()
    print(f"TRANSCRIPT FROM LIVE CALL: {text!r}")
    return text


if __name__ == "__main__":
    wav = sys.argv[1] if len(sys.argv) > 1 else "phrase2.wav"
    text = asyncio.run(main(wav))
    low = text.lower()
    # phrase2 speaks a phone number -> digits must come through the live call.
    ok = any(d in low for d in ("9", "8", "7", "nine", "eight", "number")) and len(low) > 5
    print("RESULT:", "PASS — real audio transcribed through LiveKit" if ok else "FAIL")
    sys.exit(0 if ok else 1)
