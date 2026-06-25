"""Pluggable speech-to-text.

MockSTT is deterministic and dependency-free for local dev/tests. WhisperSTT
lazily loads faster-whisper for real audio (set STT_ENGINE=whisper).
"""
from __future__ import annotations

from dataclasses import dataclass
from typing import Protocol, Sequence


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

    def transcribe(self, samples=None, sample_rate: int = 16000) -> list[Transcript]:
        line = self._script[self._i % len(self._script)]
        self._i += 1
        return [Transcript(text=line, lang=self._lang, is_final=True)]


class WhisperSTT:
    """Real STT via faster-whisper. Imported lazily so the default path stays light."""

    def __init__(self, model_size: str = "base", device: str = "cpu", lang: str | None = None):
        from faster_whisper import WhisperModel  # lazy: only when whisper is selected

        compute_type = "int8" if device == "cpu" else "float16"
        self._model = WhisperModel(model_size, device=device, compute_type=compute_type)
        self._lang = lang

    def transcribe(self, samples, sample_rate: int = 16000) -> list[Transcript]:
        import numpy as np

        audio = np.asarray(samples, dtype="float32")
        segments, info = self._model.transcribe(audio, language=self._lang, vad_filter=True)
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


def build(engine: str, model: str = "base", device: str = "cpu", lang: str | None = None) -> STTEngine:
    if engine == "whisper":
        return WhisperSTT(model_size=model, device=device, lang=lang)
    return MockSTT(lang=lang or "en")
