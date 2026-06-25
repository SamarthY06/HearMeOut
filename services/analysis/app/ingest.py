"""Client for the Go control plane's internal transcript ingest API."""
from __future__ import annotations

from typing import Any

import httpx


class IngestError(Exception):
    pass


class IngestClient:
    def __init__(self, base_url: str, token: str, client: httpx.Client | None = None, timeout: float = 5.0):
        self._base = base_url.rstrip("/")
        self._token = token
        self._client = client or httpx.Client(timeout=timeout)

    def _headers(self) -> dict[str, str]:
        return {"Authorization": f"Bearer {self._token}", "Content-Type": "application/json"}

    def post_segment(
        self,
        session_id: str,
        text: str,
        speaker_id: str | None = None,
        lang: str | None = None,
        start_ms: int | None = None,
        end_ms: int | None = None,
        is_final: bool = True,
    ) -> dict[str, Any]:
        body: dict[str, Any] = {"session_id": session_id, "text": text, "is_final": is_final}
        if speaker_id:
            body["speaker_id"] = speaker_id
        if lang:
            body["lang"] = lang
        if start_ms is not None:
            body["start_ms"] = start_ms
        if end_ms is not None:
            body["end_ms"] = end_ms
        r = self._client.post(f"{self._base}/internal/v1/transcripts", json=body, headers=self._headers())
        if r.status_code >= 300:
            raise IngestError(f"ingest failed {r.status_code}: {r.text}")
        return r.json()

    def close(self) -> None:
        self._client.close()
