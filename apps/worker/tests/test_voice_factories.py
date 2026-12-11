"""Tests for STT, TTS, and LLM provider factories."""

import pytest
from livekit.plugins import deepgram, openai

from app.config import Settings
from app.voice.llm_openrouter import create_llm
from app.voice.stt_factory import create_stt
from app.voice.tts_factory import create_tts

TEST_SECRET = "test-hmac-secret-0123456789abcdef"


def test_create_stt_returns_groq_whisper() -> None:
    settings = Settings(internal_hmac_secret=TEST_SECRET, groq_api_key="gsk-test-key")
    stt = create_stt(settings)
    assert isinstance(stt, openai.STT)
    assert stt.model == "whisper-large-v3-turbo"
    assert "api.groq.com" in stt.provider


def test_create_stt_requires_groq_key() -> None:
    settings = Settings(internal_hmac_secret=TEST_SECRET, groq_api_key="")
    with pytest.raises(ValueError, match="GROQ_API_KEY"):
        create_stt(settings)


def test_create_tts_selects_groq_primary_and_deepgram_fallback() -> None:
    groq_settings = Settings(
        internal_hmac_secret=TEST_SECRET,
        tts_provider="groq",
        groq_api_key="gsk-test-key",
    )
    groq_tts = create_tts(groq_settings)
    assert isinstance(groq_tts, openai.TTS)
    assert "api.groq.com" in groq_tts.provider

    deepgram_settings = Settings(
        internal_hmac_secret=TEST_SECRET,
        tts_provider="deepgram",
        deepgram_api_key="dg-test-key",
    )
    dg_tts = create_tts(deepgram_settings)
    assert isinstance(dg_tts, deepgram.TTS)


def test_create_tts_validates_provider_keys() -> None:
    with pytest.raises(ValueError, match="GROQ_API_KEY"):
        create_tts(Settings(internal_hmac_secret=TEST_SECRET, tts_provider="groq", groq_api_key=""))

    with pytest.raises(ValueError, match="DEEPGRAM_API_KEY"):
        create_tts(
            Settings(internal_hmac_secret=TEST_SECRET, tts_provider="deepgram", deepgram_api_key="")
        )


def test_create_llm_prefers_openrouter_and_falls_back_to_groq() -> None:
    or_settings = Settings(
        internal_hmac_secret=TEST_SECRET,
        openrouter_api_key="or-test-key",
        groq_api_key="gsk-test-key",
    )
    or_llm = create_llm(or_settings)
    assert isinstance(or_llm, openai.LLM)
    assert "openrouter.ai" in or_llm.provider

    groq_only_settings = Settings(
        internal_hmac_secret=TEST_SECRET,
        openrouter_api_key="",
        groq_api_key="gsk-test-key",
    )
    groq_llm = create_llm(groq_only_settings)
    assert isinstance(groq_llm, openai.LLM)
    assert "api.groq.com" in groq_llm.provider

    with pytest.raises(ValueError):
        create_llm(
            Settings(internal_hmac_secret=TEST_SECRET, openrouter_api_key="", groq_api_key="")
        )
