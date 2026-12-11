"""LLM factory for OpenRouter (:free) primary with Groq LLM fallback."""

from livekit.plugins import openai

from app.config import Settings

GROQ_BASE_URL = "https://api.groq.com/openai/v1"


def create_llm(settings: Settings) -> openai.LLM:
    """Create an OpenRouter LLM instance, falling back to Groq if OpenRouter is unconfigured."""
    if settings.openrouter_api_key.strip():
        return openai.LLM.with_openrouter(
            model=settings.openrouter_model,
            api_key=settings.openrouter_api_key,
        )
    if settings.groq_api_key.strip():
        return create_groq_fallback_llm(settings)
    raise ValueError("OPENROUTER_API_KEY or GROQ_API_KEY must be configured")


def create_groq_fallback_llm(settings: Settings) -> openai.LLM:
    """Create the Groq LLM fallback client."""
    if not settings.groq_api_key.strip():
        raise ValueError("GROQ_API_KEY is required for Groq LLM fallback")
    return openai.LLM(
        model=settings.groq_llm_model,
        api_key=settings.groq_api_key,
        base_url=GROQ_BASE_URL,
    )
