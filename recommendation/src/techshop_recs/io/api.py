"""Client for the Go internal API: client-credentials token, then streamed NDJSON exports.

Exports end with {"end":true} only when Go finished without error; a missing trailer means the
stream was cut, so the run stops instead of training on half the data.
"""

from __future__ import annotations

import json
from collections.abc import Iterator
from datetime import UTC, datetime, timedelta
from typing import Any, Self

import httpx

from .contracts import CatalogueRow, ImpressionRow, InteractionRow

SCOPE = "recs.export"
TIMEOUT = httpx.Timeout(30.0, read=300.0)
MAX_LINE = 1 << 20


class ExportError(RuntimeError):
    """The export could not be read completely."""


class ExportClient:
    def __init__(
        self,
        base_url: str,
        client_id: str,
        client_secret: str,
        transport: httpx.BaseTransport | None = None,
    ) -> None:
        # Redirects are never followed, so credentials only reach the configured host.
        self._http = httpx.Client(
            base_url=base_url.rstrip("/"),
            timeout=TIMEOUT,
            follow_redirects=False,
            transport=transport,
        )
        self._id = client_id
        self._secret = client_secret
        self._token = ""
        self._expires = datetime.min.replace(tzinfo=UTC)

    def close(self) -> None:
        self._http.close()

    def __enter__(self) -> Self:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()

    def _bearer(self) -> str:
        # Renew a minute early; Go's tokens last five minutes.
        if not self._token or datetime.now(UTC) >= self._expires - timedelta(minutes=1):
            r = self._http.post(
                "/auth/token",
                json={"clientId": self._id, "clientSecret": self._secret, "scope": SCOPE},
            )
            if r.status_code != 200:
                raise ExportError(f"token request refused ({r.status_code})")
            body = r.json()
            self._token = body["accessToken"]
            self._expires = datetime.fromisoformat(body["expiresAt"])
        return self._token

    def _stream(self, path: str, params: dict[str, str] | None = None) -> Iterator[dict[str, Any]]:
        headers = {"Authorization": f"Bearer {self._bearer()}", "Accept": "application/x-ndjson"}
        with self._http.stream("GET", path, params=params, headers=headers) as r:
            if r.status_code != 200:
                r.read()
                raise ExportError(f"GET {path} failed ({r.status_code}): {r.text[:200]}")
            ended = False
            for line in r.iter_lines():
                if not line:
                    continue
                if ended:
                    raise ExportError(f"{path}: data after the end marker")
                if len(line) > MAX_LINE:
                    raise ExportError(f"{path}: line too long")
                row = json.loads(line)
                if row == {"end": True}:
                    ended = True
                    continue
                yield row
            if not ended:
                raise ExportError(f"{path}: export was cut short (no end marker)")

    def catalogue(self) -> Iterator[CatalogueRow]:
        for row in self._stream("/recs/export/catalogue"):
            yield CatalogueRow.model_validate(row)

    def interactions(
        self, since: datetime, until: datetime | None = None
    ) -> Iterator[InteractionRow]:
        for row in self._stream("/recs/export/interactions", _window(since, until)):
            yield InteractionRow.model_validate(row)

    def impressions(
        self, since: datetime, until: datetime | None = None
    ) -> Iterator[ImpressionRow]:
        """Shelf impressions labelled with clicks (consenting signed-in shoppers only)."""
        for row in self._stream("/recs/export/impressions", _window(since, until)):
            yield ImpressionRow.model_validate(row)


def _window(since: datetime, until: datetime | None) -> dict[str, str]:
    params = {"since": since.astimezone(UTC).isoformat().replace("+00:00", "Z")}
    if until is not None:
        params["until"] = until.astimezone(UTC).isoformat().replace("+00:00", "Z")
    return params
