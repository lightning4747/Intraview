"""Tests for HMAC-SHA256 internal RPC authentication and fail-fast secret validation."""

import io
import time

import docx
import pytest
from fastapi.testclient import TestClient
from pydantic import ValidationError

from app.config import Settings
from app.main import create_app
from app.security.hmac_auth import sign_request

TEST_SECRET = "test-hmac-secret-0123456789abcdef"


def _make_docx_bytes(text: str = "Senior Backend Engineer") -> bytes:
    doc = docx.Document()
    doc.add_paragraph(text)
    buf = io.BytesIO()
    doc.save(buf)
    return buf.getvalue()


def test_empty_hmac_secret_fails_startup(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.delenv("INTERNAL_HMAC_SECRET", raising=False)
    with pytest.raises(ValidationError):
        Settings(internal_hmac_secret="")
    with pytest.raises(ValidationError):
        Settings(internal_hmac_secret="   ")
    with pytest.raises(ValidationError):
        create_app()


def test_healthz_is_unsigned() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)

    resp = client.get("/healthz")
    assert resp.status_code == 200
    assert resp.json() == {"status": "ok"}
    assert client.head("/healthz").status_code == 200
    assert client.head("/").status_code == 200


def test_openapi_and_docs_are_disabled() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)

    for path in ("/docs", "/redoc", "/openapi.json"):
        resp = client.get(path)
        assert resp.status_code == 404, f"expected 404 for {path}, got {resp.status_code}"


def test_internal_parse_requires_hmac_headers() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)

    resp = client.post("/internal/parse", content=b"hello")
    assert resp.status_code == 401


def test_internal_parse_valid_hmac_succeeds() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)
    body = _make_docx_bytes("Distributed Systems Resume")
    headers = sign_request(TEST_SECRET, "POST", "/internal/parse", body)

    resp = client.post("/internal/parse", content=body, headers=headers)
    assert resp.status_code == 200
    assert "Distributed Systems Resume" in resp.json()["text"]


def test_internal_parse_rejects_expired_and_future_timestamps() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)
    body = _make_docx_bytes("Resume")

    expired_ts = int(time.time()) - 61
    expired_headers = sign_request(
        TEST_SECRET, "POST", "/internal/parse", body, timestamp=expired_ts
    )
    assert client.post("/internal/parse", content=body, headers=expired_headers).status_code == 401

    future_ts = int(time.time()) + 61
    future_headers = sign_request(TEST_SECRET, "POST", "/internal/parse", body, timestamp=future_ts)
    assert client.post("/internal/parse", content=body, headers=future_headers).status_code == 401


def test_internal_parse_rejects_tampered_body_and_wrong_path() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)
    body = _make_docx_bytes("Original")
    headers = sign_request(TEST_SECRET, "POST", "/internal/parse", body)

    tampered = body + b"tampered"
    assert client.post("/internal/parse", content=tampered, headers=headers).status_code == 401

    wrong_path_headers = sign_request(TEST_SECRET, "POST", "/internal/other", body)
    resp = client.post("/internal/parse", content=body, headers=wrong_path_headers)
    assert resp.status_code == 401


def test_internal_parse_rejects_malformed_timestamp() -> None:
    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)

    resp = client.post(
        "/internal/parse",
        content=b"abc",
        headers={
            "X-Intraview-Timestamp": "not-an-int",
            "X-Intraview-Signature": "deadbeef",
        },
    )
    assert resp.status_code == 401
