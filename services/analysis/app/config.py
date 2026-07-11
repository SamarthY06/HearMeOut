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
    stt_engine: str         # openai (real whisper-1) | mock (dev/CI). Used ONLY
                            # when the admin transcription toggle is ON; regardless
                            # of this value, transcription is gated by that toggle.
    default_lang: str | None
    moderation_engine: str  # openai | cloud (real, prod default) | mock (dev/CI)


def load() -> Config:
    return Config(
        control_plane_url=os.getenv("CONTROL_PLANE_URL", "http://localhost:8080"),
        ingest_token=os.getenv("ANALYSIS_INGEST_TOKEN", ""),
        livekit_url=os.getenv("LIVEKIT_URL", "ws://localhost:7880"),
        livekit_api_key=os.getenv("LIVEKIT_API_KEY", ""),
        livekit_api_secret=os.getenv("LIVEKIT_API_SECRET", ""),
        # Real OpenAI whisper-1 by default (needs OPENAI_API_KEY; build() degrades
        # to mock if absent). NOTE: call transcription is additionally gated by the
        # runtime admin toggle (agent.transcription_enabled), which defaults to OFF,
        # so setting this does NOT by itself cause any audio to be transcribed.
        stt_engine=os.getenv("STT_ENGINE", "openai"),
        default_lang=os.getenv("STT_LANG") or None,
        # Real cloud moderation by default; the OpenAI key comes from OPENAI_API_KEY
        # (build() degrades to mock with a clear error if that key is absent).
        moderation_engine=os.getenv("MODERATION_ENGINE", "openai"),
    )
