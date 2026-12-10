"""Weighted, time-decayed subject × item matrix (docs/recommendations.md §3.1, G1 weights)."""

from __future__ import annotations

from dataclasses import dataclass
from datetime import datetime

import numpy as np
import polars as pl
from scipy.sparse import csr_matrix

# How much each action says about interest. Purchases count most; a view is a weak signal.
EVENT_WEIGHTS: dict[str, float] = {
    "product_view": 1.0,
    "rec_click": 1.0,
    "search_click": 1.0,
    "save": 3.0,
    "add_to_cart": 5.0,
    "begin_checkout": 5.0,
    "purchase": 10.0,
}


def weighted(
    events: pl.DataFrame, now: datetime, half_life_days: float | None = None
) -> pl.DataFrame:
    """Adds a `weight` column: event weight, optionally halved every `half_life_days`."""
    w = pl.col("event").replace_strict(EVENT_WEIGHTS, default=0.0, return_dtype=pl.Float64)
    if half_life_days:
        age = (pl.lit(now) - pl.col("occurred_at")).dt.total_seconds() / 86_400.0
        w = w * (0.5 ** (age.clip(lower_bound=0.0) / half_life_days))
    return events.with_columns(weight=w)


@dataclass(frozen=True)
class Matrix:
    """Rows are subjects, columns are products; index lists map positions back to ids."""

    values: csr_matrix
    subjects: list[str]
    items: list[str]

    @property
    def item_index(self) -> dict[str, int]:
        return {p: i for i, p in enumerate(self.items)}


def subject_item_matrix(events: pl.DataFrame, items: list[str], now: datetime) -> Matrix:
    """Only consenting subjects (subject_id present); weights summed then log-dampened."""
    personal = weighted(events.filter(pl.col("subject_id").is_not_null()), now, half_life_days=90)
    agg = personal.group_by("subject_id", "product_id").agg(pl.col("weight").sum())
    subjects = sorted(agg["subject_id"].unique().to_list())
    s_idx = {s: i for i, s in enumerate(subjects)}
    i_idx = {p: i for i, p in enumerate(items)}
    agg = agg.filter(pl.col("product_id").is_in(items))
    rows = np.array([s_idx[s] for s in agg["subject_id"].to_list()], dtype=np.int32)
    cols = np.array([i_idx[p] for p in agg["product_id"].to_list()], dtype=np.int32)
    vals = np.log1p(agg["weight"].to_numpy()).astype(np.float32)
    m = csr_matrix((vals, (rows, cols)), shape=(len(subjects), len(items)), dtype=np.float32)
    return Matrix(m, subjects, items)
