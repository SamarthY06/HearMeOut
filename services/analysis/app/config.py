"""Environment-driven configuration for the analysis worker (12-factor)."""
from __future__ import annotations

import os
from dataclasses import dataclass


@dataclass
class Config:
    control_plane_url: str  # Go server base URL (ingest API lives here)
    ingest_token: str       # shared service token for /internal/v1/transcripts
    livekit_url: str
    livekit_api_key: str
    livekit_api_secret: str
    stt_engine: str         # mock (only engine; no real STT is wired)
    default_lang: str | None
    moderation_engine: str  # openai | cloud (real, prod default) | mock (dev/CI)


def load() -> Config:
    return Config(
        control_plane_url=os.getenv("CONTROL_PLANE_URL", "http://localhost:8080"),
        ingest_token=os.getenv("ANALYSIS_INGEST_TOKEN", ""),
        livekit_url=os.getenv("LIVEKIT_URL", "ws://localhost:7880"),
        livekit_api_key=os.getenv("LIVEKIT_API_KEY", ""),
        livekit_api_secret=os.getenv("LIVEKIT_API_SECRET", ""),
        stt_engine=os.getenv("STT_ENGINE", "mock"),
        default_lang=os.getenv("STT_LANG") or None,
        # Real cloud moderation by default; the OpenAI key comes from OPENAI_API_KEY
        # (build() degrades to mock with a clear error if that key is absent).
        moderation_engine=os.getenv("MODERATION_ENGINE", "openai"),
    )
