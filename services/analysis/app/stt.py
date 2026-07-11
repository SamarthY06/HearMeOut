"""Pluggable speech-to-text.

MockSTT is deterministic and dependency-free for local dev/tests. There is
currently NO real (production) STT engine: the self-hosted faster-whisper path
was removed and no cloud STT (e.g. OpenAI Whisper API) is wired yet, so build()
always returns MockSTT. STT_ENGINE is kept for forward-compatibility but any
value resolves to the mock until a real engine is added.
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


def build(engine: str | None = None, lang: str | None = None) -> STTEngine:
    """No real STT engine is wired yet (self-hosted Whisper was removed), so this
    always returns MockSTT regardless of STT_ENGINE. When a cloud STT is added,
    branch on `engine` here."""
    return MockSTT(lang=lang or "en")
