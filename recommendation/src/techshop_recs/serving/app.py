"""The recommender's API, called only by the Go backend (bearer RECS_API_TOKEN).

- GET  /v1/results/latest             manifest of the newest finished set, or 204
- GET  /v1/results/{version}/records  that set's records as NDJSON
- POST /v1/score                      live scores for candidates (Go flag recs.live_service)
"""

from __future__ import annotations

import hmac
from collections.abc import Iterator
from pathlib import Path
from typing import Annotated, Any

from fastapi import Depends, FastAPI, Header, HTTPException, Request, Response
from fastapi.responses import JSONResponse, StreamingResponse

from ..io.contracts import VERSION_RE, Score, ScoreRequest, ScoreResponse
from ..io.store import ResultStore
from .health import router as health_router
from .loader import Loader


def _authorise(request: Request, authorization: Annotated[str, Header()] = "") -> None:
    token: str = request.app.state.token
    given = (
        authorization.removeprefix("Bearer ").strip() if authorization.startswith("Bearer ") else ""
    )
    # No token configured means nobody gets in, rather than everybody.
    if not token or not hmac.compare_digest(given.encode(), token.encode()):
        raise HTTPException(
            status_code=401, detail="unauthorised", headers={"WWW-Authenticate": "Bearer"}
        )


Auth = Depends(_authorise)


def create_app(store: ResultStore, artifact_dir: str | Path, token: str) -> FastAPI:
    app = FastAPI(title="TechShop recommender", docs_url=None, redoc_url=None, openapi_url=None)
    app.state.store = store
    app.state.loader = Loader(artifact_dir)
    app.state.token = token
    app.include_router(health_router)

    @app.get("/v1/results/latest", dependencies=[Auth], response_model=None)
    def latest() -> Response | dict[str, Any]:
        manifest = store.latest()
        if manifest is None:
            return Response(status_code=204)
        return manifest

    @app.get("/v1/results/{version}/records", dependencies=[Auth])
    def records(version: str) -> StreamingResponse:
        if not VERSION_RE.match(version):
            raise HTTPException(status_code=404, detail="unknown version")
        lines = store.records(version)
        if lines is None:
            raise HTTPException(status_code=404, detail="unknown version")

        def body(src: Iterator[str]) -> Iterator[bytes]:
            for line in src:
                yield (line + "\n").encode()

        return StreamingResponse(body(lines), media_type="application/x-ndjson")

    @app.post("/v1/score", dependencies=[Auth], response_model=None)
    def score(req: ScoreRequest) -> JSONResponse | dict[str, Any]:
        scorer = app.state.loader.current()
        if not scorer.ready:
            return JSONResponse({"detail": "no live model is loaded"}, status_code=503)
        context = [str(p) for p in req.context_product_ids]
        candidates = [str(p) for p in req.candidate_product_ids]
        scores = scorer.score(context, candidates)
        resp = ScoreResponse(
            scores=[Score.model_validate({"product_id": p, "score": s}) for p, s in scores.items()]
        )
        return resp.model_dump(by_alias=True, mode="json")

    return app
