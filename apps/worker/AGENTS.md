# apps/worker — Python Worker Agent Instructions

- **Boundaries**: `app.main` -> `app.voice` -> `{app.documents, app.security, app.config}`. `app.voice` must never import `app.documents` or `app.main`; `app.voice.answer_checks` uses stdlib only. Enforced by `import-linter` (`[tool.importlinter]` in `pyproject.toml`).
- **Security**: Never add unsigned routes other than `GET /healthz`. `INTERNAL_HMAC_SECRET` must fail startup if empty. Document parsing must run in the isolated subprocess with magic-byte validation, 5 MiB cap, DOCX zip-bomb checks, and timeout kill.
- **Testing**: Run `.venv/bin/ruff check .`, `.venv/bin/pytest`, and `make test-worker`. Never call live Groq, OpenRouter, Deepgram, or LiveKit Cloud APIs in tests.
