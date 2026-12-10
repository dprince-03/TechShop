"""/health (the process is up) and /ready (it can reach its own result store)."""

from __future__ import annotations

from fastapi import APIRouter, Request, Response

router = APIRouter()


@router.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@router.get("/ready")
def ready(request: Request, response: Response) -> dict[str, str]:
    if request.app.state.store.ping():
        return {"status": "ready"}
    response.status_code = 503
    return {"status": "store unavailable"}
