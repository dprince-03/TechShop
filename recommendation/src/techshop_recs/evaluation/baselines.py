"""Baselines every model must beat: global popularity (personal shelves) and "same category,
best rated" (item-to-item shelves; what the market's related products did before)."""

from __future__ import annotations

import polars as pl

from ..features.catalogue import bayesian_rating
from ..models.base import Neighbours, Ranked


def popularity_ranked(events: pl.DataFrame) -> Ranked:
    counts = (
        events.group_by("product_id").len().sort(["len", "product_id"], descending=[True, False])
    )
    return list(
        zip(counts["product_id"].to_list(), counts["len"].cast(pl.Float64).to_list(), strict=True)
    )


def same_category_best_rated(catalogue: pl.DataFrame, k: int = 20) -> Neighbours:
    rated = catalogue.select("product_id", "category_id").with_columns(r=bayesian_rating(catalogue))
    by_cat: dict[str, Ranked] = {}
    for (cat,), part in rated.sort(["r", "product_id"], descending=[True, False]).group_by(
        "category_id", maintain_order=True
    ):
        by_cat[str(cat)] = list(zip(part["product_id"].to_list(), part["r"].to_list(), strict=True))
    out: Neighbours = {}
    for pid, cat in zip(rated["product_id"].to_list(), rated["category_id"].to_list(), strict=True):
        out[pid] = [(p, s) for p, s in by_cat[cat] if p != pid][:k]
    return out
