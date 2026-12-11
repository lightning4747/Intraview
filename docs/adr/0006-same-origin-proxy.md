# ADR 0006: Same-Origin Proxy via Cloudflare Pages Functions

## Status
Accepted

## Context
In production, the frontend is hosted on Cloudflare Pages (`*.pages.dev`) while the Go API is hosted on Render (`*.onrender.com`). Browsers block or restrict third-party cookies (`SameSite=None`) across distinct sites, and CORS preflights add latency and surface area.

## Decision
Serve the SPA and `/api/*` from the same origin by deploying a Cloudflare Pages Function (`apps/web/functions/api/[[path]].ts`) that proxies `/api/*` requests to `API_ORIGIN` (the Render API). The proxy injects `X-Proxy-Secret` (`PROXY_SHARED_SECRET`) and forwards `Cookie` and `Set-Cookie` headers so session cookies remain first-party `SameSite=Lax`.

LiveKit webhooks (`/webhooks/livekit`) bypass the proxy and hit the Render API URL directly, authenticated by LiveKit's webhook signature.

## Alternatives Considered
- **Cross-origin `SameSite=None; Secure` cookies**: Blocked by default in Safari/privacy-hardened browsers and requires CORS credential configuration across domains.
- **Custom root domain with subdomains**: Requires purchasing and configuring DNS for a custom domain; still less strict than same-origin.

## Consequences
- **Positive**: First-party `HttpOnly`, `SameSite=Lax` cookies work in all browsers without CORS credential exposure. Strict `Origin` validation protects state-changing routes against CSRF.
- **Negative**: Adds one edge hop on `/api/*` calls and requires `PROXY_SHARED_SECRET` + `ALLOWED_ORIGINS` alignment between Cloudflare Pages and Render.
