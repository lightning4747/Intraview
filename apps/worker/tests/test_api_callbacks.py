"""Tests for HMAC-signed worker->API callbacks and /internal/interviews/{id}/join."""

import json
from typing import Any

import httpx
import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app
from app.security.hmac_auth import (
    NONCE_HEADER,
    SIGNATURE_HEADER,
    TIMESTAMP_HEADER,
    sign_request,
    verify_hmac_headers,
)
from app.voice.agent import ApiCallbackClient

TEST_SECRET = "test-hmac-secret-0123456789abcdef"


@pytest.mark.asyncio
async def test_api_callback_client_signs_started_heartbeat_and_complete() -> None:
    recorded: list[tuple[str, dict[str, Any] | None]] = []

    def handler(request: httpx.Request) -> httpx.Response:
        body = request.content
        verify_hmac_headers(
            secret=TEST_SECRET,
            timestamp_header=request.headers.get(TIMESTAMP_HEADER),
            nonce_header=request.headers.get(NONCE_HEADER),
            signature_header=request.headers.get(SIGNATURE_HEADER),
            method=request.method,
            path=request.url.path,
            body=body,
            require_nonce=True,
        )
        payload = json.loads(body.decode("utf-8")) if body else None
        recorded.append((request.url.path, payload))
        return httpx.Response(200, json={"ok": True})

    async_client = httpx.AsyncClient(transport=httpx.MockTransport(handler))
    callbacks = ApiCallbackClient("http://api.test", TEST_SECRET, client=async_client)

    turns = [{"questionIndex": 0, "question": "Tell me about X", "answer": "I built X"}]
    await callbacks.send_started("iv-123")
    await callbacks.send_heartbeat("iv-123", turns, answer_count=1, duration_seconds=45)
    await callbacks.send_complete("iv-123", turns, answer_count=1, duration_seconds=90)
    await async_client.aclose()

    assert recorded == [
        ("/internal/interviews/iv-123/started", None),
        (
            "/internal/interviews/iv-123/heartbeat",
            {"transcript": turns, "answerCount": 1, "durationSeconds": 45},
        ),
        (
            "/internal/interviews/iv-123/complete",
            {"transcript": turns, "answerCount": 1, "durationSeconds": 90},
        ),
    ]


def test_internal_join_interview_requires_hmac_and_accepts_valid_request(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    dispatched: list[tuple[str, str]] = []

    async def fake_dispatch(
        interview_id: str, room_name: str, plan: dict[str, Any], settings: Settings
    ) -> None:
        dispatched.append((interview_id, room_name))

    monkeypatch.setattr("app.main.dispatch_join", fake_dispatch)

    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)

    payload = json.dumps(
        {
            "roomName": "intraview-iv-999",
            "plan": {"interviewId": "iv-999", "identity": "candidate-1", "questions": []},
        }
    ).encode("utf-8")

    unsigned = client.post("/internal/interviews/iv-999/join", content=payload)
    assert unsigned.status_code == 401

    headers = sign_request(TEST_SECRET, "POST", "/internal/interviews/iv-999/join", payload)
    headers["Content-Type"] = "application/json"
    signed = client.post("/internal/interviews/iv-999/join", content=payload, headers=headers)
    assert signed.status_code == 202
    assert signed.json() == {"status": "accepted", "interviewId": "iv-999"}
    assert dispatched == [("iv-999", "intraview-iv-999")]


async def test_interviewer_ask_handles_question_with_index_key() -> None:
    from types import SimpleNamespace
    from unittest.mock import AsyncMock

    from app.voice.agent import Interviewer

    sent: list[tuple[str, dict[str, Any]]] = []

    class FakeSpeech:
        def add_done_callback(self, _cb: Any) -> None:
            return None

    class FakeSession:
        def say(self, *_args: Any, **_kwargs: Any) -> FakeSpeech:
            return FakeSpeech()

    class FakeAgent(Interviewer):
        @property
        def session(self) -> Any:  # type: ignore[override]
            return FakeSession()

        async def send(self, kind: str, **payload: Any) -> None:
            sent.append((kind, payload))

    ctx = SimpleNamespace(room=SimpleNamespace(local_participant=AsyncMock()))
    plan = {
        "interviewId": "iv-1",
        "identity": "candidate-1",
        "questions": [{"index": 0, "topic": "Systems", "text": "Explain Postgres MVCC."}],
    }
    agent = FakeAgent(ctx, plan, answer_model=AsyncMock())
    await agent.ask(opening=True)

    assert sent == [
        ("question", {"index": 0, "topic": "Systems", "text": "Explain Postgres MVCC."})
    ]
