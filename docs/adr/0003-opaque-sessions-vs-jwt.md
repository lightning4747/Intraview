# ADR 0003: Opaque Server-Side Sessions vs JWT

## Status
Accepted

## Context
Intraview handles user resumes, interview transcripts, and account deletion (`DELETE /api/v1/me`). Compromised or logged-out sessions must be revocable immediately, and tokens must not expose user identifiers or remain valid after account deletion.

## Decision
Issue 256-bit random opaque session tokens stored in an `HttpOnly`, `SameSite=Lax` cookie (`intraview_session`). Store only `SHA-256(token)` in the `sessions` PostgreSQL table with a 7-day sliding TTL (touched when `expires_at - now < 1h`).

## Alternatives Considered
- **Stateless JWTs**: Cannot be revoked on logout or `DELETE /api/v1/me` without adding a revocation list (which reintroduces a DB lookup on every request). Short-lived access + refresh tokens add client refresh complexity for no gain on a single-region Postgres app.

## Consequences
- **Positive**: Immediate revocation on logout, password change, or `DELETE /api/v1/me` (cascade delete). Zero token-signing key rotation risk. Database compromise exposes only SHA-256 hashes, not raw tokens.
- **Negative**: Every authenticated request performs a single indexed lookup (`sessions JOIN users`). Acceptable for our scale and already needed to read current `credit_balance`.
