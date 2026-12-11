"""HMAC-SHA256 request signing and verification for /internal/* endpoints."""

import hashlib
import hmac
import time

from fastapi import HTTPException, Request, status

TIMESTAMP_HEADER = "X-Intraview-Timestamp"
SIGNATURE_HEADER = "X-Intraview-Signature"
MAX_TIMESTAMP_SKEW_SECONDS = 60


def compute_signature(
    secret: str,
    timestamp: int | str,
    method: str,
    path: str,
    body: bytes,
) -> str:
    """Compute hex(HMAC-SHA256(secret, '{ts}.{method}.{path}.{sha256_hex(body)}'))."""
    body_hash = hashlib.sha256(body).hexdigest()
    canonical = f"{timestamp}.{method.upper()}.{path}.{body_hash}".encode()
    return hmac.new(secret.encode("utf-8"), canonical, hashlib.sha256).hexdigest()


def sign_request(
    secret: str,
    method: str,
    path: str,
    body: bytes = b"",
    timestamp: int | None = None,
) -> dict[str, str]:
    """Return signed X-Intraview-Timestamp and X-Intraview-Signature headers."""
    if not secret or not secret.strip():
        raise ValueError("INTERNAL_HMAC_SECRET must be non-empty")
    ts = int(time.time()) if timestamp is None else int(timestamp)
    sig = compute_signature(secret, ts, method, path, body)
    return {
        TIMESTAMP_HEADER: str(ts),
        SIGNATURE_HEADER: sig,
    }


def verify_hmac_headers(
    *,
    secret: str,
    timestamp_header: str | None,
    signature_header: str | None,
    method: str,
    path: str,
    body: bytes,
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

    expected = compute_signature(secret, ts, method, path, body)
    if not hmac.compare_digest(expected, signature_header.strip().lower()):
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Invalid request signature",
        )


async def verify_hmac(request: Request) -> None:
    """FastAPI dependency enforcing HMAC-SHA256 authentication on /internal/* routes."""
    secret: str = request.app.state.settings.internal_hmac_secret
    body = await request.body()
    verify_hmac_headers(
        secret=secret,
        timestamp_header=request.headers.get(TIMESTAMP_HEADER),
        signature_header=request.headers.get(SIGNATURE_HEADER),
        method=request.method,
        path=request.url.path,
        body=body,
    )
