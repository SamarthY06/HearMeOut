import json

import httpx
import pytest

from app.ingest import IngestClient, IngestError


def _client(handler) -> IngestClient:
    return IngestClient("http://server:8080", "tok", client=httpx.Client(transport=httpx.MockTransport(handler)))


def test_post_segment_builds_correct_request():
    seen = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["url"] = str(request.url)
        seen["auth"] = request.headers.get("authorization")
        seen["json"] = json.loads(request.content)
        return httpx.Response(
            201,
            json={"segment": {"id": "x"}, "findings": [{"category": "scam", "severity": 3, "rule": "upi_request"}]},
        )

    res = _client(handler).post_segment(
        "sess-1", "send money to upi", speaker_id="spk-1", lang="en", start_ms=0, end_ms=4000
    )

    assert seen["url"].endswith("/internal/v1/transcripts")
    assert seen["auth"] == "Bearer tok"
    body = seen["json"]
    assert body["session_id"] == "sess-1"
    assert body["speaker_id"] == "spk-1"
    assert body["lang"] == "en"
    assert body["start_ms"] == 0
    assert body["is_final"] is True
    assert len(res["findings"]) == 1


def test_post_segment_omits_optional_fields():
    seen = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["json"] = json.loads(request.content)
        return httpx.Response(201, json={"segment": {}, "findings": []})

    _client(handler).post_segment("s", "hi")
    assert "speaker_id" not in seen["json"]
    assert "lang" not in seen["json"]
    assert seen["json"]["session_id"] == "s"


def test_post_segment_raises_on_error_status():
    def handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(404, json={"error": {"code": "session_not_found"}})

    with pytest.raises(IngestError):
        _client(handler).post_segment("s", "hi")
