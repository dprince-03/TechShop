"""Data thresholds and beat-the-baseline checks (configs/gates.yaml, docs/recommendations.md §3.2).

A generator contributes only when (1) there is enough data for it and (2) it beats its baseline
offline. Each decision is recorded with its reason, so the manifest explains every model's state.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from functools import cache
from typing import Any

import polars as pl
import yaml

from .models.base import CONFIG_DIR

# Stat names a gate may use, as `min_<stat>` keys in gates.yaml.
STATS = ("products", "users", "interactions", "orders", "sessions", "labelled_impressions")


@cache
def gates() -> dict[str, Any]:
    return dict(yaml.safe_load((CONFIG_DIR / "gates.yaml").read_text()) or {})


@dataclass(frozen=True)
class DataStats:
    products: int = 0
    users: int = 0
    interactions: int = 0
    orders: int = 0
    sessions: int = 0
    labelled_impressions: int = 0  # rows in lists with a click (data/load.labelled_lists)

    @classmethod
    def of(
        cls, catalogue: pl.DataFrame, events: pl.DataFrame, labelled: pl.DataFrame | None = None
    ) -> DataStats:
        personal = events.filter(pl.col("subject_id").is_not_null())
        orders = events.filter(pl.col("source") == "order")
        visits = events.filter(pl.col("source") == "event")
        return cls(
            products=catalogue.height,
            users=personal["subject_id"].n_unique(),
            interactions=personal.height,
            orders=orders["group_id"].n_unique(),
            sessions=visits["group_id"].n_unique(),
            labelled_impressions=0 if labelled is None else labelled.height,
        )

    def as_dict(self) -> dict[str, int]:
        return {s: getattr(self, s) for s in STATS}


@dataclass
class Decision:
    model: str
    on: bool
    reason: str
    metrics: dict[str, float] = field(default_factory=dict)
    baseline: dict[str, float] = field(default_factory=dict)

    def as_dict(self) -> dict[str, Any]:
        return {
            "on": self.on,
            "reason": self.reason,
            "metrics": self.metrics,
            "baseline": self.baseline,
        }


def data_gate(model: str, stats: DataStats, ignore: bool = False) -> Decision:
    rule = gates().get(model, {})
    if ignore:
        return Decision(model, True, "data gate ignored (development)")
    missing = [
        f"{stat} {getattr(stats, stat)} < {need}"
        for stat in STATS
        if (need := rule.get(f"min_{stat}")) is not None and getattr(stats, stat) < int(need)
    ]
    if missing:
        return Decision(model, False, "not enough data: " + ", ".join(missing))
    return Decision(model, True, "enough data")


def baseline_gate(
    decision: Decision, metrics: dict[str, float], baseline: dict[str, float], cases: int
) -> Decision:
    """Turns a model off unless it beats the baseline on the primary metric."""
    ev = gates().get("evaluation", {})
    metric, gain, min_cases = (
        str(ev.get("metric", "ndcg")),
        float(ev.get("min_gain", 0.0)),
        int(ev.get("min_cases", 20)),
    )
    decision.metrics, decision.baseline = metrics, baseline
    if not decision.on:
        return decision
    day_one = bool(gates().get(decision.model, {}).get("day_one", False))
    if cases < min_cases:
        decision.on = day_one
        decision.reason = (
            f"only {cases} test cases; on as a day-one model"
            if day_one
            else f"only {cases} test cases (< {min_cases})"
        )
        return decision
    ours, theirs = metrics.get(metric, 0.0), baseline.get(metric, 0.0)
    if ours > theirs + gain:
        decision.reason = f"{metric} {ours:.4f} beats baseline {theirs:.4f}"
    else:
        decision.on = False
        decision.reason = f"{metric} {ours:.4f} does not beat baseline {theirs:.4f}"
    return decision
