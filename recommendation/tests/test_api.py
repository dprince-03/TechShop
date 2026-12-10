"""The export client: client credentials, streamed NDJSON, and refusal of cut-short exports."""

from __future__ import annotations

import json
from datetime import UTC, datetime, timedelta
from typing import Any

import httpx
import pytest

from techshop_recs.io.api import ExportClient, ExportError

SECRET = "s" * 40


def transport(
    rows: list[dict[str, Any]], trailer: bool = True, seen: list[httpx.Request] | None = None
) -> httpx.MockTransport:
    def handle(req: httpx.Request) -> httpx.Response:
        if seen is not None:
            seen.append(req)
        if req.url.path == "/internal/auth/token":
            body = json.loads(req.content)
            if body["clientSecret"] != SECRET:
                return httpx.Response(401)
            assert body["scope"] == "recs.export"
            exp = (datetime.now(UTC) + timedelta(minutes=5)).isoformat()
            return httpx.Response(200, json={"accessToken": "tok", "expiresAt": exp})
        if req.headers.get("authorization") != "Bearer tok":
            return httpx.Response(401)
        if req.url.path == "/internal/recs/export/redirect":
            return httpx.Response(302, headers={"location": "https://elsewhere.example/"})
        lines = [json.dumps(r) for r in rows] + ([json.dumps({"end": True})] if trailer else [])
        return httpx.Response(200, content="\n".join(lines).encode())

    return httpx.MockTransport(handle)


def client(t: httpx.MockTransport, secret: str = SECRET) -> ExportClient:
    return ExportClient("http://api:8081/internal", "recommender", secret, transport=t)


def test_reads_catalogue_and_interactions(
    raw: tuple[list[dict[str, Any]], list[dict[str, Any]]],
) -> None:
    seen: list[httpx.Request] = []
    with client(transport(raw[0][:3], seen=seen)) as c:
        assert len(list(c.catalogue())) == 3
    with client(transport(raw[1][:5], seen=seen)) as c:
        since = datetime(2026, 1, 1, tzinfo=UTC)
        assert len(list(c.interactions(since))) == 5
    assert seen[-1].url.params["since"] == "2026-01-01T00:00:00Z"
    # One token per client, reused for the export call.
    assert [r.url.path for r in seen].count("/internal/auth/token") == 2


def test_reads_impressions() -> None:
    row = {
        "listId": "l1",
        "subjectId": "s" * 32,
        "surface": "trending",
        "strategy": "popularity",
        "productId": "8f1c2b8e-1c1a-4b7e-9a2e-0d5f3c1b2a11",
        "position": 0,
        "clicked": True,
        "shownAt": "2026-12-01T10:00:00Z",
        "newField": 1,
    }
    seen: list[httpx.Request] = []
    with client(transport([row], seen=seen)) as c:
        until = datetime(2026, 12, 2, tzinfo=UTC)
        rows = list(c.impressions(until - timedelta(days=30), until))
    assert len(rows) == 1 and rows[0].clicked and rows[0].list_id == "l1"
    assert seen[-1].url.path == "/internal/recs/export/impressions"
    assert seen[-1].url.params["until"] == "2026-12-02T00:00:00Z"


def test_cut_short_export_is_an_error(
    raw: tuple[list[dict[str, Any]], list[dict[str, Any]]],
) -> None:
    with (
        client(transport(raw[0][:3], trailer=False)) as c,
        pytest.raises(ExportError, match="cut short"),
    ):
        list(c.catalogue())


def test_wrong_secret_and_redirects_are_refused() -> None:
    with client(transport([]), secret="wrong") as c, pytest.raises(ExportError, match="token"):
        list(c.catalogue())
    with client(transport([])) as c, pytest.raises(ExportError, match="302"):
        list(c._stream("/recs/export/redirect"))
