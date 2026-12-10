"""G1: time-decayed popularity (τ = 7 days; view 1, save 3, cart 5, buy 10).

Always on: it never needs much data and is the last fallback for every shelf.
"""

from __future__ import annotations

from datetime import timedelta

import polars as pl

from ..features.interactions import weighted
from .base import Ranked, TrainingData, params

WINDOWS = {"7d": timedelta(days=7), "30d": timedelta(days=30)}


class Popularity:
    name = "popularity"

    def __init__(self) -> None:
        p = params(self.name)
        self.tau_days = float(p.get("tau_days", 7))
        self.top_n = int(p.get("top_n", 500))
        self.ranked: dict[str, Ranked] = {}

    def fit(self, data: TrainingData) -> Popularity:
        decayed = weighted(data.events, data.now, half_life_days=self.tau_days)
        for window, length in WINDOWS.items():
            recent = decayed.filter(pl.col("occurred_at") > data.now - length)
            scores = (
                recent.group_by("product_id")
                .agg(pl.col("weight").sum())
                .filter(pl.col("weight") > 0)
                .sort(["weight", "product_id"], descending=[True, False])
                .head(self.top_n)
            )
            self.ranked[window] = list(
                zip(scores["product_id"].to_list(), scores["weight"].to_list(), strict=True)
            )
        return self

    def recommend(self, seen: set[str], k: int, window: str = "30d") -> Ranked:
        """Most popular products the subject hasn't interacted with (the personal baseline)."""
        return [(p, s) for p, s in self.ranked.get(window, []) if p not in seen][:k]
