"""Pluggable speech-to-text.

MockSTT is deterministic and dependency-free for local dev/tests. CloudSTT is the
real engine: it sends each audio window to OpenAI's whisper-1 transcription API
(post-window batch, ~$0.006/min) and returns the text. build() selects by
STT_ENGINE: 'openai'/'cloud'/'whisper' -> CloudSTT (needs OPENAI_API_KEY),
anything else (incl. 'mock' / unset) -> MockSTT.
"""
from __future__ import annotations

import io
import logging
import os
import wave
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
    """Encode a float32 [-1, 1] mono sample array to 16-bit PCM WAV bytes."""
    import numpy as np

    arr = np.asarray(samples, dtype="float32")
    pcm16 = np.clip(arr, -1.0, 1.0)
    pcm16 = (pcm16 * 32767.0).astype("<i2")  # int16 little-endian
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(sample_rate)
        w.writeframes(pcm16.tobytes())
    return buf.getvalue()


class CloudSTT:
    """OpenAI whisper-1 transcription of each audio window. Language is
    auto-detected (no forced language) so Hindi/English calls both work. Failures
    are swallowed (empty result) so a transcription hiccup never breaks the call.
    """

    def __init__(self, lang: str | None = None):
        self._api_key = os.getenv("OPENAI_API_KEY", "").strip()
        self._base_url = os.getenv("OPENAI_BASE_URL", "https://api.openai.com").rstrip("/")
        self._model = os.getenv("STT_MODEL", "whisper-1")
        try:
            self._timeout = float(os.getenv("STT_TIMEOUT_SEC", "30"))
        except ValueError:
            self._timeout = 30.0
        self._lang = lang
        if not self._api_key:
            log.error("CloudSTT: OPENAI_API_KEY is not set; transcription will no-op")

    def transcribe(self, samples=None, sample_rate: int = TARGET_SR) -> list[Transcript]:
        if samples is None or not self._api_key:
            return []
        try:
            import numpy as np

            arr = np.asarray(samples, dtype="float32")
            if arr.size == 0:
                return []
            wav = _to_wav_bytes(arr, sample_rate)
        except Exception as e:  # noqa: BLE001
            log.warning("CloudSTT: failed to encode audio: %s", e)
            return []
        try:
            import httpx

            resp = httpx.post(
                f"{self._base_url}/v1/audio/transcriptions",
                headers={"Authorization": f"Bearer {self._api_key}"},
                files={"file": ("audio.wav", wav, "audio/wav")},
                data={"model": self._model},  # no language -> auto-detect
                timeout=self._timeout,
            )
            resp.raise_for_status()
            text = (resp.json().get("text") or "").strip()
            return [Transcript(text=text, lang=None)] if text else []
        except Exception as e:  # noqa: BLE001 - best-effort, never crash the call
            log.warning("CloudSTT: transcription request failed: %s", e)
            return []


def build(engine: str | None = None, lang: str | None = None) -> STTEngine:
    """Select the STT engine. 'openai'/'cloud'/'whisper' -> real whisper-1
    (CloudSTT, needs OPENAI_API_KEY); anything else -> MockSTT."""
    name = (engine or "mock").strip().lower()
    if name in ("openai", "cloud", "whisper"):
        return CloudSTT(lang=lang)
    return MockSTT(lang=lang or "en")
