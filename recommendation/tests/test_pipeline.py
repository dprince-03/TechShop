"""The nightly run end to end with a fake export client and the file store."""

from __future__ import annotations

import json
from collections.abc import Iterator
from datetime import datetime
from pathlib import Path
from typing import Any

from techshop_recs.io.contracts import CatalogueRow, InteractionRow
from techshop_recs.io.store import FileResultStore
from techshop_recs.pipelines.nightly import run

from .conftest import NOW


class FakeExports:
    def __init__(self, raw: tuple[list[dict[str, Any]], list[dict[str, Any]]]) -> None:
        self.raw = raw
        self.windows: list[tuple[datetime, datetime | None]] = []

    def catalogue(self) -> Iterator[CatalogueRow]:
        return (CatalogueRow.model_validate(r) for r in self.raw[0])

    def interactions(
        self, since: datetime, until: datetime | None = None
    ) -> Iterator[InteractionRow]:
        self.windows.append((since, until))
        return (InteractionRow.model_validate(r) for r in self.raw[1])


def test_gated_run_ships_only_what_the_data_supports(raw: Any, tmp_path: Path) -> None:
    exports = FakeExports(raw)
    store = FileResultStore(tmp_path)
    result = run(exports, store, tmp_path, history_days=90, now=NOW)
    models = result.manifest.metrics["models"]
    # Synthetic data is far below the real thresholds: only the day-one models ship.
    assert models["popularity"]["on"] and models["content"]["on"]
    for off in (
        "als",
        "bpr",
        "two_tower",
        "bought_together",
        "also_viewed",
        "sequence",
        "ranker",
        "blender",
    ):
        assert not models[off]["on"], off
    assert "not enough data" in models["als"]["reason"]
    assert set(result.manifest.row_counts) == {"popularity", "item_neighbour"}
    assert exports.windows[0][0] == exports.windows[0][1] - __import__("datetime").timedelta(
        days=90
    )  # type: ignore[operator]

    latest = store.latest()
    assert latest is not None and latest["version"] == result.manifest.version
    lines = list(store.records(result.manifest.version) or [])
    assert len(lines) == sum(result.manifest.row_counts.values())
    assert all(json.loads(line)["type"] in {"popularity", "item_neighbour"} for line in lines)
    run_dir = tmp_path / "runs" / result.manifest.version
    assert (run_dir / "manifest.json").exists() and "| content | yes |" in (
        run_dir / "report.md"
    ).read_text()


def test_development_run_switches_everything_on(raw: Any, tmp_path: Path) -> None:
    result = run(FakeExports(raw), FileResultStore(tmp_path), tmp_path, now=NOW, ignore_gates=True)
    counts = result.manifest.row_counts
    assert counts["subject_candidate"] > 0 and counts["item_neighbour"] > 0
    kinds = {r.kind for r in result.outcome.records if r.type == "item_neighbour"}  # type: ignore[union-attr]
    assert kinds == {"similar", "bought_together", "also_viewed"}
    assert result.outcome.dropped == 0
    assert result.manifest.metrics["models"]["ranker"]["on"] is False
