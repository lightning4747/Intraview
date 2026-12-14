"""Property-based and isolation tests for Python parser and answer checks."""

from __future__ import annotations

import os
from unittest.mock import patch

import pytest
from hypothesis import given, settings
from hypothesis import strategies as st

from app.documents.parser import (
    MAX_PDF_PAGES,
    DocumentValidationError,
    detect_document_kind,
    parse_document,
)
from app.voice.answer_checks import transcript_action


@given(payload=st.binary(min_size=1, max_size=4096))
@settings(max_examples=40, deadline=None)
def test_hypothesis_arbitrary_bytes_never_crash_detect(payload: bytes) -> None:
    if payload.startswith(b"%PDF-"):
        assert detect_document_kind(payload) == "pdf"
        return
    try:
        kind = detect_document_kind(payload)
        assert kind == "docx"
    except DocumentValidationError:
        pass


@given(text=st.text(max_size=300))
@settings(max_examples=40, deadline=None)
def test_hypothesis_transcript_action_is_deterministic(text: str) -> None:
    first = transcript_action(text)
    second = transcript_action(text)
    assert first == second


def test_parse_document_scrubs_parent_env_secrets(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("INTERNAL_HMAC_SECRET", "top-secret-hmac")
    monkeypatch.setenv("OPENROUTER_API_KEY", "sk-or-secret")

    captured_env: dict[str, str] = {}

    class FakeProc:
        returncode = 0

        def communicate(self, input: bytes, timeout: float) -> tuple[bytes, bytes]:
            return b"extracted resume", b""

    def fake_popen(*args: object, **kwargs: object) -> FakeProc:
        env = kwargs.get("env")
        assert isinstance(env, dict)
        captured_env.update(env)
        return FakeProc()

    with patch("app.documents.parser.subprocess.Popen", side_effect=fake_popen):
        out = parse_document(b"%PDF-1.4\n%%EOF", timeout_seconds=5.0)

    assert out == "extracted resume"
    assert "INTERNAL_HMAC_SECRET" not in captured_env
    assert "OPENROUTER_API_KEY" not in captured_env
    assert "PYTHONPATH" in captured_env


def test_pdf_page_limit_constant_is_bounded() -> None:
    assert MAX_PDF_PAGES == 40
    assert os.name == "posix"
