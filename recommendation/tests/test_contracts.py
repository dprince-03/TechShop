"""Records and manifests follow Go's import rules (backend/.../recommendations/importer.go)."""

from __future__ import annotations

import json
import math
import uuid
from datetime import UTC, datetime, timedelta
from typing import Any

import pytest
from pydantic import ValidationError

from techshop_recs.io.contracts import (
    CatalogueRow,
    InteractionRow,
    ItemNeighbour,
    ItemVector,
    Manifest,
    Popularity,
    SubjectCandidate,
    to_line,
)

A, B = uuid.uuid4(), uuid.uuid4()
SUBJECT = "a" * 32


def test_lines_use_go_field_names() -> None:
    line = json.loads(
        to_line(
            ItemNeighbour(kind="similar", product_id=A, neighbour_product_id=B, score=0.5, rank=1)
        )
    )
    assert line == {
        "type": "item_neighbour",
        "kind": "similar",
        "productId": str(A),
        "neighbourProductId": str(B),
        "score": 0.5,
        "rank": 1,
    }
    cand = json.loads(
        to_line(SubjectCandidate(subject_id=SUBJECT, product_id=A, score=1.0, rank=3))
    )
    assert cand["subjectId"] == SUBJECT and cand["type"] == "subject_candidate"


@pytest.mark.parametrize(
    "build",
    [
        lambda: ItemNeighbour(
            kind="similar", product_id=A, neighbour_product_id=A, score=1, rank=1
        ),
        lambda: ItemNeighbour(
            kind="similar", product_id=A, neighbour_product_id=B, score=1, rank=0
        ),
        lambda: ItemNeighbour(
            kind="similar", product_id=A, neighbour_product_id=B, score=1, rank=1001
        ),
        lambda: ItemNeighbour(kind="other", product_id=A, neighbour_product_id=B, score=1, rank=1),
        lambda: Popularity(window="7d", product_id=A, score=math.nan, rank=1),
        lambda: Popularity(window="1d", product_id=A, score=1, rank=1),
        lambda: SubjectCandidate(subject_id="short", product_id=A, score=1, rank=1),
        lambda: SubjectCandidate(subject_id="a" * 31 + "!", product_id=A, score=1, rank=1),
        lambda: ItemVector(product_id=A, vector=[0.1] * 7),
        lambda: ItemVector(product_id=A, vector=[0.1] * 513),
        lambda: ItemVector(product_id=A, vector=[0.1] * 7 + [math.inf]),
    ],
)
def test_records_go_would_drop_are_refused(build: Any) -> None:
    with pytest.raises(ValidationError):
        build()


def test_manifest_rules() -> None:
    now = datetime.now(UTC)
    ok = Manifest(
        version="20261201T000000Z",
        trained_at=now,
        data_cutoff=now,
        code_version="t",
        metrics={},
        row_counts={},
    )
    out = json.loads(ok.model_dump_json(by_alias=True))
    assert set(out) == {"version", "trainedAt", "dataCutoff", "codeVersion", "metrics", "rowCounts"}
    with pytest.raises(ValidationError):
        Manifest(
            version="bad/version",
            trained_at=now,
            data_cutoff=now,
            code_version="t",
            metrics={},
            row_counts={},
        )
    with pytest.raises(ValidationError):
        Manifest(
            version="v1",
            trained_at=now,
            data_cutoff=now + timedelta(hours=1),
            code_version="t",
            metrics={},
            row_counts={},
        )


def test_export_rows_parse_and_tolerate_new_fields(
    raw: tuple[list[dict[str, Any]], list[dict[str, Any]]],
) -> None:
    CatalogueRow.model_validate(raw[0][0] | {"somethingNew": 1})
    InteractionRow.model_validate(raw[1][0] | {"somethingNew": 1})
    with pytest.raises(ValidationError):
        InteractionRow.model_validate(raw[1][0] | {"event": "card_number"})
