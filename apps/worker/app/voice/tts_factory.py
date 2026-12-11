"""Text-to-speech factory supporting Groq TTS primary and Deepgram Aura fallback."""

from livekit.agents import tts
from livekit.plugins import deepgram, openai

from app.config import Settings

GROQ_BASE_URL = "https://api.groq.com/openai/v1"


def create_tts(settings: Settings) -> tts.TTS:
    """Create a TTS provider from settings (Groq primary, Deepgram Aura fallback)."""
    provider = settings.tts_provider.strip().lower()
    if provider == "groq":
        if not settings.groq_api_key.strip():
            raise ValueError("GROQ_API_KEY is required when TTS_PROVIDER=groq")
        return openai.TTS(
            model=settings.groq_tts_model,
            voice=settings.groq_tts_voice,
            api_key=settings.groq_api_key,
            base_url=GROQ_BASE_URL,
            response_format="wav",
        )
    if provider == "deepgram":
        if not settings.deepgram_api_key.strip():
            raise ValueError("DEEPGRAM_API_KEY is required when TTS_PROVIDER=deepgram")
        return deepgram.TTS(
            model=settings.deepgram_tts_model,
            api_key=settings.deepgram_api_key,
        )
    raise ValueError(f"Unsupported TTS_PROVIDER: {settings.tts_provider}")
