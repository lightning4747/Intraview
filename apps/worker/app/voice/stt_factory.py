"""Speech-to-text factory using Groq Whisper."""

from livekit.plugins import openai

from app.config import Settings

GROQ_BASE_URL = "https://api.groq.com/openai/v1"


def create_stt(settings: Settings) -> openai.STT:
    """Create a Groq Whisper STT instance configured from worker settings."""
    if not settings.groq_api_key.strip():
        raise ValueError("GROQ_API_KEY is required for Groq Whisper STT")

    return openai.STT(
        model=settings.groq_stt_model,
        api_key=settings.groq_api_key,
        base_url=GROQ_BASE_URL,
        language="en",
        use_realtime=False,
    )
