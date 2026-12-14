"""HMAC-SHA256 request signing and verification for /internal/* endpoints."""

from __future__ import annotations

import hashlib
import hmac
import threading
import time
import uuid

from fastapi import HTTPException, Request, status

TIMESTAMP_HEADER = "X-Intraview-Timestamp"
NONCE_HEADER = "X-Intraview-Nonce"
SIGNATURE_HEADER = "X-Intraview-Signature"
MAX_TIMESTAMP_SKEW_SECONDS = 60
_MAX_REPLAY_CACHE_ENTRIES = 10000
_DEFAULT_MAX_BODY_BYTES = (5 * 1024 * 1024) + (64 * 1024)


class NonceReplayCache:
    """Thread-safe bounded cache of seen HMAC nonces to block replay within the skew window."""

    def __init__(self, ttl_seconds: int = MAX_TIMESTAMP_SKEW_SECONDS * 2 + 5) -> None:
        self._lock = threading.Lock()
        self._entries: dict[str, float] = {}
        self._ttl = float(ttl_seconds)

    def check_and_mark(self, nonce: str, now: float | None = None) -> bool:
        current = time.time() if now is None else float(now)
        with self._lock:
            expired = [k for k, exp in self._entries.items() if exp <= current]
            for k in expired:
                del self._entries[k]

            if nonce in self._entries:
                return False

            if len(self._entries) >= _MAX_REPLAY_CACHE_ENTRIES:
                oldest = next(iter(self._entries))
                del self._entries[oldest]

            self._entries[nonce] = current + self._ttl
            return True


def compute_signature(
    secret: str,
    timestamp: int | str,
    method: str,
    path: str,
    body: bytes,
    nonce: str | None = None,
) -> str:
    """Compute hex(HMAC-SHA256(secret, canonical)) with optional nonce."""
    body_hash = hashlib.sha256(body).hexdigest()
    if nonce:
        canonical = f"{timestamp}.{nonce}.{method.upper()}.{path}.{body_hash}".encode()
    else:
        canonical = f"{timestamp}.{method.upper()}.{path}.{body_hash}".encode()
    return hmac.new(secret.encode("utf-8"), canonical, hashlib.sha256).hexdigest()


def sign_request(
    secret: str,
    method: str,
    path: str,
    body: bytes = b"",
    timestamp: int | None = None,
    nonce: str | None = None,
) -> dict[str, str]:
    """Return signed X-Intraview-Timestamp, X-Intraview-Nonce, and X-Intraview-Signature headers."""
    if not secret or not secret.strip():
        raise ValueError("INTERNAL_HMAC_SECRET must be non-empty")
    ts = int(time.time()) if timestamp is None else int(timestamp)
    resolved_nonce = uuid.uuid4().hex if nonce is None else nonce
    sig = compute_signature(secret, ts, method, path, body, nonce=resolved_nonce or None)
    headers = {
        TIMESTAMP_HEADER: str(ts),
        SIGNATURE_HEADER: sig,
    }
    if resolved_nonce:
        headers[NONCE_HEADER] = resolved_nonce
    return headers


def verify_hmac_headers(
    *,
    secret: str,
    timestamp_header: str | None,
    signature_header: str | None,
    method: str,
    path: str,
    body: bytes,
    nonce_header: str | None = None,
    require_nonce: bool = False,
    replay_cache: NonceReplayCache | None = None,
    now: int | None = None,
    max_skew_seconds: int = MAX_TIMESTAMP_SKEW_SECONDS,
) -> None:
    """Verify HMAC signature and replay window, raising HTTPException(401) on failure."""
    if not secret or not secret.strip():
        raise HTTPException(
            status_code=status.HTTP_500_INTERNAL_SERVER_ERROR,
            detail="Internal authentication is not configured",
        )
    if not timestamp_header or not signature_header:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Missing authentication headers",
        )
    nonce = (nonce_header or "").strip()
    if require_nonce and (not nonce or len(nonce) > 128):
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Missing authentication nonce",
        )
    try:
        ts = int(timestamp_header)
    except ValueError as err:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Invalid timestamp header",
        ) from err

    current_ts = int(time.time()) if now is None else int(now)
    if abs(current_ts - ts) > max_skew_seconds:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Request timestamp outside allowed window",
        )

    expected = compute_signature(secret, ts, method, path, body, nonce=nonce or None)
    if not hmac.compare_digest(expected, signature_header.strip().lower()):
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Invalid request signature",
        )

    if (
        replay_cache is not None
        and nonce
        and not replay_cache.check_and_mark(nonce, now=current_ts)
    ):
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Replayed authentication nonce",
        )


async def read_bounded_body(request: Request, max_bytes: int) -> bytes:
    """Stream request body up to max_bytes, rejecting oversized payloads with 413."""
    content_length = request.headers.get("content-length")
    if content_length is not None:
        try:
            if int(content_length) > max_bytes:
                raise HTTPException(
                    status_code=status.HTTP_413_REQUEST_ENTITY_TOO_LARGE,
                    detail="Request body exceeds maximum allowed size",
                )
        except ValueError:
            pass

    chunks: list[bytes] = []
    total = 0
    async for chunk in request.stream():
        total += len(chunk)
        if total > max_bytes:
            raise HTTPException(
                status_code=status.HTTP_413_REQUEST_ENTITY_TOO_LARGE,
                detail="Request body exceeds maximum allowed size",
            )
        chunks.append(chunk)

    body = b"".join(chunks)
    request._body = body  # noqa: SLF001 - cache bounded body for downstream form/json handlers
    return body


async def verify_hmac(request: Request) -> None:
    """FastAPI dependency enforcing HMAC-SHA256 auth and replay protection on /internal/*."""
    settings = request.app.state.settings
    secret: str = settings.internal_hmac_secret
    max_upload = getattr(settings, "max_upload_bytes", 5 * 1024 * 1024)
    max_body = max_upload + (64 * 1024) if max_upload > 0 else _DEFAULT_MAX_BODY_BYTES

    replay_cache: NonceReplayCache | None = getattr(request.app.state, "hmac_replay_cache", None)
    if replay_cache is None:
        replay_cache = NonceReplayCache()
        request.app.state.hmac_replay_cache = replay_cache

    body = await read_bounded_body(request, max_body)
    verify_hmac_headers(
        secret=secret,
        timestamp_header=request.headers.get(TIMESTAMP_HEADER),
        nonce_header=request.headers.get(NONCE_HEADER),
        signature_header=request.headers.get(SIGNATURE_HEADER),
        method=request.method,
        path=request.url.path,
        body=body,
        require_nonce=True,
        replay_cache=replay_cache,
    )
