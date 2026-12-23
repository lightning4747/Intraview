"""FastAPI application for the Intraview document and voice worker."""

from __future__ import annotations

import base64
import binascii
import os
from typing import Any

import anyio
from fastapi import BackgroundTasks, Depends, FastAPI, HTTPException, Request, status
from fastapi.responses import JSONResponse
from pydantic import BaseModel

from app.config import Settings
from app.documents.parser import (
    DocumentParseError,
    DocumentParseTimeoutError,
    DocumentSizeError,
    DocumentValidationError,
    parse_document,
)
from app.security.hmac_auth import verify_hmac
from app.voice.agent import dispatch_join


class JoinInterviewRequest(BaseModel):
    """Payload sent by the Go API to ask the worker to join a LiveKit room."""

    roomName: str
    plan: dict[str, Any]


async def _extract_upload_bytes(request: Request, max_bytes: int) -> bytes:
    content_type = request.headers.get("content-type", "").lower()
    if content_type.startswith("multipart/form-data"):
        form = await request.form()
        upload = form.get("file")
        if upload is None or not hasattr(upload, "read"):
            raise HTTPException(
                status_code=status.HTTP_422_UNPROCESSABLE_ENTITY,
                detail="Missing 'file' field in multipart upload",
            )
        return await upload.read()

    raw_body = await request.body()
    if len(raw_body) > max_bytes:
        raise HTTPException(
            status_code=status.HTTP_413_REQUEST_ENTITY_TOO_LARGE,
            detail="Document exceeds maximum allowed size",
        )

    if content_type.startswith("application/json"):
        try:
            payload = await request.json()
            encoded = payload.get("content_base64") or payload.get("data") or ""
            return base64.b64decode(encoded, validate=True)
        except (ValueError, binascii.Error) as err:
            raise HTTPException(
                status_code=status.HTTP_422_UNPROCESSABLE_ENTITY,
                detail="Invalid base64 document payload",
            ) from err

    return raw_body


def create_app(settings: Settings | None = None) -> FastAPI:
    """Create the FastAPI app; fails fast if INTERNAL_HMAC_SECRET is missing/empty."""
    resolved_settings = settings if settings is not None else Settings()  # type: ignore[call-arg]
    application = FastAPI(
        title="Intraview Worker",
        version="0.1.0",
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
    )
    application.state.settings = resolved_settings
    from app.security.hmac_auth import NonceReplayCache

    application.state.hmac_replay_cache = NonceReplayCache()

    @application.api_route("/", methods=["GET", "HEAD"])
    @application.api_route("/healthz", methods=["GET", "HEAD"])
    async def healthz() -> dict[str, str]:
        return {"status": "ok"}

    @application.post("/internal/parse", dependencies=[Depends(verify_hmac)])
    async def internal_parse(request: Request) -> JSONResponse:
        cfg: Settings = request.app.state.settings
        data = await _extract_upload_bytes(request, cfg.max_upload_bytes)
        if len(data) > cfg.max_upload_bytes:
            raise HTTPException(
                status_code=status.HTTP_413_REQUEST_ENTITY_TOO_LARGE,
                detail="Document exceeds maximum allowed size",
            )

        try:
            text = await anyio.to_thread.run_sync(
                parse_document,
                data,
                cfg.parse_timeout_seconds,
            )
        except DocumentSizeError as err:
            code = (
                status.HTTP_413_REQUEST_ENTITY_TOO_LARGE
                if len(data) > cfg.max_upload_bytes
                else status.HTTP_422_UNPROCESSABLE_ENTITY
            )
            raise HTTPException(status_code=code, detail=str(err)) from err
        except DocumentValidationError as err:
            raise HTTPException(
                status_code=status.HTTP_422_UNPROCESSABLE_ENTITY,
                detail=str(err),
            ) from err
        except DocumentParseTimeoutError as err:
            raise HTTPException(
                status_code=status.HTTP_504_GATEWAY_TIMEOUT,
                detail=str(err),
            ) from err
        except DocumentParseError as err:
            raise HTTPException(
                status_code=status.HTTP_500_INTERNAL_SERVER_ERROR,
                detail=str(err),
            ) from err

        return JSONResponse({"text": text})

    @application.post(
        "/internal/interviews/{interview_id}/join",
        status_code=status.HTTP_202_ACCEPTED,
        dependencies=[Depends(verify_hmac)],
    )
    async def internal_join_interview(
        interview_id: str,
        payload: JoinInterviewRequest,
        request: Request,
        background_tasks: BackgroundTasks,
    ) -> dict[str, str]:
        cfg: Settings = request.app.state.settings
        background_tasks.add_task(
            dispatch_join,
            interview_id,
            payload.roomName,
            payload.plan,
            cfg,
        )
        return {"status": "accepted", "interviewId": interview_id}

    return application


app: FastAPI | None = create_app() if os.getenv("INTERNAL_HMAC_SECRET") else None
