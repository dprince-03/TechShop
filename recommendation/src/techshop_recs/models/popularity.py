"""G1: time-decayed popularity (τ = 7 days; view 1, save 3, cart 5, buy 10).

Always on: it never needs much data and is the last fallback for every shelf. Besides the
site-wide lists it ranks the last 7 days per category (a product counts for its category and the
parents) and per delivery state, but only where enough distinct products were bought or viewed
for a ranking to mean something; Go falls back to the site-wide list everywhere else.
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
        self.group_top_n = int(p.get("group_top_n", 50))
        self.min_group_products = int(p.get("min_group_products", 8))
        self.ranked: dict[str, Ranked] = {}
        self.by_category: dict[str, Ranked] = {}  # 7-day, by category id
        self.by_state: dict[str, Ranked] = {}  # 7-day, by state code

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
        week = decayed.filter(pl.col("occurred_at") > data.now - WINDOWS["7d"])
        cats = data.catalogue.select("product_id", "category_ids").explode("category_ids")
        in_category = week.join(cats, on="product_id").rename({"category_ids": "group"})
        self.by_category = self._grouped(in_category)
        in_state = week.filter(pl.col("state_code").is_not_null()).with_columns(
            group=pl.col("state_code")
        )
        self.by_state = self._grouped(in_state)
        return self

    def _grouped(self, rows: pl.DataFrame) -> dict[str, Ranked]:
        """Top products per group, for groups with at least min_group_products scored products."""
        scores = (
            rows.group_by("group", "product_id")
            .agg(pl.col("weight").sum())
            .filter(pl.col("weight") > 0)
        )
        big = (
            scores.group_by("group")
            .len()
            .filter(pl.col("len") >= self.min_group_products)
            .select("group")
        )
        top = (
            scores.join(big, on="group", how="semi")
            .sort(["group", "weight", "product_id"], descending=[False, True, False])
            .group_by("group", maintain_order=True)
            .head(self.group_top_n)
        )
        out: dict[str, Ranked] = {}
        for (group,), part in top.group_by("group", maintain_order=True):
            out[str(group)] = list(
                zip(part["product_id"].to_list(), part["weight"].to_list(), strict=True)
            )
        return out

    def recommend(self, seen: set[str], k: int, window: str = "30d") -> Ranked:
        """Most popular products the subject hasn't interacted with (the personal baseline)."""
        return [(p, s) for p, s in self.ranked.get(window, []) if p not in seen][:k]
