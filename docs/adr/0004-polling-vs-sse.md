# ADR 0004: Short Polling vs Server-Sent Events (SSE)

## Status
Accepted

## Context
Async resume roasts, resume improvements, and interview finalizations typically complete in 3 to 15 seconds. The frontend (`apps/web`) communicates with `apps/api` through a Cloudflare Pages Function proxy (`functions/api/[[path]].ts`).

## Decision
Use TanStack Query polling (`GET /api/v1/jobs/{id}` and `GET /api/v1/interviews/{id}`) that stops automatically when the resource reaches a terminal status (`COMPLETED`, `FAILED`, `REFUNDED`).

## Alternatives Considered
- **SSE / WebSockets**: Long-lived HTTP streams consume proxy worker time on Cloudflare Pages Functions and hold open connections across Render's HTTP timeouts and container restarts. Reconnection logic also duplicates state-fetch logic.

## Consequences
- **Positive**: Stateless HTTP `GET` requests work cleanly through Cloudflare Pages Functions, survive API restarts without reconnect bugs, and require zero connection-state tracking in Go.
- **Negative**: Adds up to one polling interval (1–2s) of latency to observing job completion. Negligible compared to 3–10s LLM inference times.
