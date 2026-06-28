"""Pluggable speech-to-text.

MockSTT is deterministic and dependency-free for local dev/tests. WhisperSTT
lazily loads faster-whisper for real audio (set STT_ENGINE=whisper).

faster-whisper requires **16 kHz, mono, float32 in [-1, 1]**. The LiveKit agent
requests 16 kHz mono frames (so no resampling on the common path), but WhisperSTT
also normalises int16→float32 and resamples defensively so it's correct for any
input.
"""
from __future__ import annotations

from dataclasses import dataclass
from typing import Protocol, Sequence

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


def to_float32_16k(samples, sample_rate: int):
    """Normalise arbitrary PCM samples to mono float32 in [-1, 1] at 16 kHz.

    Accepts int16 or float32 numpy arrays (1-D mono, or 2-D [n, channels]).
    int16 is scaled by 1/32768; multi-channel is averaged to mono; a sample rate
    other than 16 kHz is resampled by linear interpolation (adequate for speech).
    """
    import numpy as np

    audio = np.asarray(samples)
    if audio.dtype == np.int16:
        audio = audio.astype(np.float32) / 32768.0
    else:
        audio = audio.astype(np.float32)
        # If float ints sneaked in (e.g. |x|>1.5), assume int16-range and scale.
        peak = float(np.max(np.abs(audio))) if audio.size else 0.0
        if peak > 1.5:
            audio = audio / 32768.0
    if audio.ndim == 2:  # [n, channels] -> mono
        audio = audio.mean(axis=1)
    audio = audio.reshape(-1)
    if sample_rate and sample_rate != TARGET_SR and audio.size:
        duration = audio.shape[0] / float(sample_rate)
        n_out = int(round(duration * TARGET_SR))
        if n_out > 0:
            x_old = np.linspace(0.0, duration, num=audio.shape[0], endpoint=False)
            x_new = np.linspace(0.0, duration, num=n_out, endpoint=False)
            audio = np.interp(x_new, x_old, audio).astype(np.float32)
    return np.ascontiguousarray(audio, dtype=np.float32)


class WhisperSTT:
    """Real STT via faster-whisper. Imported lazily so the default path stays light."""

    def __init__(self, model_size: str = "small", device: str = "cpu", lang: str | None = None):
        from faster_whisper import WhisperModel  # lazy: only when whisper is selected

        compute_type = "int8" if device == "cpu" else "float16"
        self._model = WhisperModel(model_size, device=device, compute_type=compute_type)
        self._lang = lang

    def transcribe(self, samples, sample_rate: int = TARGET_SR) -> list[Transcript]:
        audio = to_float32_16k(samples, sample_rate)
        if audio.size == 0:
            return []
        segments, info = self._model.transcribe(
            audio,
            language=self._lang,  # None => auto-detect (handles en + hi)
            vad_filter=True,      # skip silence -> fewer empty/hallucinated chunks
            beam_size=1,          # faster on CPU; speech moderation doesn't need beam search
        )
        out: list[Transcript] = []
        for s in segments:
            text = s.text.strip()
            if not text:
                continue
            out.append(
                Transcript(
                    text=text,
                    start_ms=int(s.start * 1000),
                    end_ms=int(s.end * 1000),
                    lang=info.language,
                    is_final=True,
                )
            )
        return out


def build(engine: str, model: str = "small", device: str = "cpu", lang: str | None = None) -> STTEngine:
    if engine == "whisper":
        return WhisperSTT(model_size=model, device=device, lang=lang)
    return MockSTT(lang=lang or "en")
