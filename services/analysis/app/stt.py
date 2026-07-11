"""Pluggable speech-to-text.

MockSTT is deterministic and dependency-free for local dev/tests. CloudSTT is
the real production engine: it sends audio windows to the OpenAI whisper-1 API.

IMPORTANT: transcription overall is gated at runtime by an admin toggle checked
in app.agent (transcription_enabled()). Even with CloudSTT wired here, no audio
is captured or transcribed while that toggle is OFF (the default). This module
only decides WHICH engine runs once the operator has turned transcription ON.
"""
from __future__ import annotations

import logging
import os
from dataclasses import dataclass
from typing import Protocol, Sequence

log = logging.getLogger("analysis.stt")

TARGET_SR = 16000


@dataclass
class Transcript:
    text: str
    start_ms: int | None = None
    end_ms: int | None = None
    lang: str | None = None
    is_final: bool = True


class STTEngine(Protocol):
    def transcribe(self, samples, sample_rate: int) -> list[Transcript]:
        ...


class MockSTT:
    """Ignores audio; emits a scripted line per call. Deterministic for tests."""

    def __init__(self, script: Sequence[str] | None = None, lang: str = "en"):
        self._script = list(script) if script else [
            "hello, thanks for taking my call",
            "i have been feeling really low lately",
        ]
        self._lang = lang
        self._i = 0

    def transcribe(self, samples=None, sample_rate: int = TARGET_SR) -> list[Transcript]:
        line = self._script[self._i % len(self._script)]
        self._i += 1
        return [Transcript(text=line, lang=self._lang, is_final=True)]


def _to_wav_bytes(samples, sample_rate: int) -> bytes:
    """Encode a float32 [-1, 1] mono numpy window to 16-bit PCM WAV, in memory."""
    import io
    import wave

    import numpy as np

    arr = np.asarray(samples, dtype="float32")
    # Clip to the valid range, then scale to signed 16-bit.
    arr = np.clip(arr, -1.0, 1.0)
    pcm = (arr * 32767.0).astype("<i2")
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(int(sample_rate))
        w.writeframes(pcm.tobytes())
    return buf.getvalue()


class CloudSTT:
    """Real STT via the OpenAI whisper-1 transcription API.

    Every call is best-effort: any network / API / encoding hiccup is logged and
    returns [] so a transcription glitch can never break the live call.
    """

    def __init__(self, lang: str | None = None):
        self._api_key = os.getenv("OPENAI_API_KEY", "")
        self._base_url = os.getenv("OPENAI_BASE_URL", "https://api.openai.com").rstrip("/")
        self._model = os.getenv("STT_MODEL", "whisper-1")
        # lang is accepted for interface parity but intentionally NOT sent to the
        # API so whisper auto-detects Hindi/English per window.
        self._lang = lang

    def transcribe(self, samples, sample_rate: int = TARGET_SR) -> list[Transcript]:
        if not self._api_key:
            log.warning("CloudSTT: OPENAI_API_KEY not set; skipping window")
            return []
        try:
            import httpx  # lazy: heavy dep, only needed on the real path

            wav = _to_wav_bytes(samples, sample_rate)
            resp = httpx.post(
                f"{self._base_url}/v1/audio/transcriptions",
                headers={"Authorization": f"Bearer {self._api_key}"},
                files={"file": ("audio.wav", wav, "audio/wav")},
                # NO language field -> whisper auto-detects the language.
                data={"model": self._model},
                timeout=30.0,
            )
            if resp.status_code >= 300:
                log.warning("CloudSTT: whisper %s: %s", resp.status_code, resp.text[:300])
                return []
            text = (resp.json() or {}).get("text", "")
            if not isinstance(text, str) or not text.strip():
                return []
            return [Transcript(text=text.strip(), is_final=True)]
        except Exception as e:  # noqa: BLE001 - never break the call over STT
            log.warning("CloudSTT: transcription failed: %s", e)
            return []


def build(engine: str | None = None, lang: str | None = None) -> STTEngine:
    """Select an STT engine.

    'openai' | 'cloud' | 'whisper' -> CloudSTT (real; needs OPENAI_API_KEY).
    Anything else (including 'mock') -> MockSTT, so CI stays dependency-free.

    Note: this only picks the engine. Whether transcription runs AT ALL is gated
    by the admin toggle in app.agent; build() is called only once ON.
    """
    name = (engine or "").strip().lower()
    if name in ("openai", "cloud", "whisper"):
        if os.getenv("OPENAI_API_KEY"):
            return CloudSTT(lang=lang)
        log.warning("STT_ENGINE=%s but OPENAI_API_KEY unset; falling back to MockSTT", name)
        return MockSTT(lang=lang or "en")
    return MockSTT(lang=lang or "en")
