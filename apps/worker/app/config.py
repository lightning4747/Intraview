"""Worker configuration loaded from environment variables."""

from typing import Literal

from pydantic import field_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    """Runtime settings for the FastAPI worker and LiveKit voice agent."""

    model_config = SettingsConfigDict(
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore",
    )

    internal_hmac_secret: str
    api_base_url: str = "http://127.0.0.1:8080"

    livekit_url: str = ""
    livekit_api_key: str = ""
    livekit_api_secret: str = ""

    groq_api_key: str = ""
    openrouter_api_key: str = ""
    deepgram_api_key: str = ""

    tts_provider: Literal["groq", "deepgram"] = "groq"
    groq_stt_model: str = "whisper-large-v3-turbo"
    groq_tts_model: str = "playai-tts"
    groq_tts_voice: str = "Fritz-PlayAI"
    deepgram_tts_model: str = "aura-2-andromeda-en"

    openrouter_model: str = "meta-llama/llama-3.3-70b-instruct:free"
    groq_llm_model: str = "llama-3.3-70b-versatile"

    max_upload_bytes: int = 5 * 1024 * 1024
    parse_timeout_seconds: float = 10.0
    interview_max_seconds: int = 600
    heartbeat_interval_seconds: float = 15.0

    @field_validator("internal_hmac_secret")
    @classmethod
    def validate_hmac_secret(cls, value: str) -> str:
        """Fail fast if INTERNAL_HMAC_SECRET is empty or whitespace."""
        if not value or not value.strip():
            raise ValueError("INTERNAL_HMAC_SECRET must be set and non-empty")
        return value
