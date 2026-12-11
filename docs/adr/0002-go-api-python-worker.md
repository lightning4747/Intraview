# ADR 0002: Go API + Python Worker Split

## Status
Accepted

## Context
Intraview needs a fast, strongly typed HTTP API for auth, atomic credit billing, River job orchestration, and LiveKit webhooks, alongside a media/document service for PDF/DOCX parsing (`pypdf`, `python-docx`) and real-time voice interviews (STT -> LLM -> TTS over WebRTC).

## Decision
Run two services:
1. **`apps/api` (Go 1.26)**: Owns PostgreSQL, River, Huma OpenAPI routing, credit ledger, session auth, and LiveKit room/token/webhook control.
2. **`apps/worker` (Python 3.11 FastAPI + `livekit-agents`)**: Owns `/internal/parse` for sandboxed document extraction and `/internal/interviews/{id}/join` for the LiveKit voice agent.

Internal calls between the two services are authenticated with HMAC-SHA256 (`X-Intraview-Timestamp`, `X-Intraview-Signature`) and a 60-second replay window.

## Alternatives Considered
- **Pure Go**: LiveKit's `agents` framework (VAD, turn detection, STT/TTS pipeline) is Python-first; reimplementing the voice pipeline in Go would require maintaining custom WebRTC audio frames and provider adapters.
- **Pure Python**: Loses Go's low memory footprint on Render Free (512 MB RAM), static binary deployment, and `riverpgxv5` transactional queue integration.

## Consequences
- **Positive**: Each service uses the strongest ecosystem for its workload. Document parsing crashes or timeouts are isolated from the API process.
- **Negative**: Two Dockerfiles and two Render services to deploy and warm up. Requires shared `INTERNAL_HMAC_SECRET` and strict schema alignment on internal callbacks.
