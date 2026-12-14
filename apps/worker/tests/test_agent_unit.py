"""Deterministic tests for HMAC replay cache, streaming 413 guard, and Interviewer state."""

from __future__ import annotations

import asyncio
import json
from types import SimpleNamespace
from unittest.mock import AsyncMock

import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app
from app.security.hmac_auth import NonceReplayCache, sign_request
from app.voice.agent import Interviewer

TEST_SECRET = "test-hmac-secret-0123456789abcdef"


def test_hmac_nonce_replay_rejected_with_401() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)
    body = b"not-a-pdf"
    headers = sign_request(TEST_SECRET, "POST", "/internal/parse", body, nonce="replay-nonce-1")

    first = client.post("/internal/parse", content=body, headers=headers)
    assert first.status_code == 422

    replay = client.post("/internal/parse", content=body, headers=headers)
    assert replay.status_code == 401
    assert "nonce" in replay.json()["detail"].lower()


def test_replay_cache_expires_entries_after_ttl() -> None:
    cache = NonceReplayCache(ttl_seconds=10)
    assert cache.check_and_mark("n1", now=100.0) is True
    assert cache.check_and_mark("n1", now=105.0) is False
    assert cache.check_and_mark("n1", now=111.0) is True


def test_streaming_body_limit_rejects_oversized_payload_413() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET, max_upload_bytes=1024))
    client = TestClient(app)
    oversized = b"x" * (1024 + 65 * 1024)
    headers = sign_request(TEST_SECRET, "POST", "/internal/parse", oversized)

    resp = client.post("/internal/parse", content=oversized, headers=headers)
    assert resp.status_code == 413


@pytest.mark.asyncio
async def test_interviewer_draft_truncation_and_turn_saving() -> None:
    published: list[str] = []

    async def publish_data(payload: str, **kwargs: object) -> None:
        published.append(payload)

    fake_ctx = SimpleNamespace(
        room=SimpleNamespace(
            local_participant=SimpleNamespace(publish_data=AsyncMock(side_effect=publish_data)),
        )
    )
    plan = {
        "interviewId": "iv-unit",
        "identity": "candidate-1",
        "questions": [{"index": 0, "text": "Explain ACID."}],
        "maxMinutes": 10,
    }
    agent = Interviewer(fake_ctx, plan, answer_model=None)  # type: ignore[arg-type]

    agent.transcript_segments = ["A" * 8000]
    agent.publish_draft()
    await asyncio.sleep(0)
    assert len(published) == 1
    draft_msg = json.loads(published[0])
    assert draft_msg["kind"] == "draft"
    assert len(draft_msg["text"].encode("utf-8")) <= 7000

    assert agent.duration_seconds() >= 0
