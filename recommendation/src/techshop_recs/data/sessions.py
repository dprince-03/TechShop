"""Clean interactions: drop products no longer in the catalogue, duplicates and bot-like visits;
build browsing sessions for item2vec and the sequence model."""

from __future__ import annotations

import polars as pl

# A visit with more product views than this is treated as a crawler, not a shopper.
MAX_VIEWS_PER_VISIT = 300


def clean(interactions: pl.DataFrame, catalogue: pl.DataFrame) -> pl.DataFrame:
    live = catalogue.select("product_id")
    events = interactions.join(live, on="product_id", how="semi")
    # Times are truncated to the minute by Go, so repeats in the same minute are one action.
    events = events.unique(
        ["group_id", "event", "product_id", "occurred_at", "source"], keep="first"
    )
    noisy = (
        events.filter((pl.col("source") == "event") & (pl.col("event") == "product_view"))
        .group_by("group_id")
        .len()
        .filter(pl.col("len") > MAX_VIEWS_PER_VISIT)
        .select("group_id")
    )
    return events.join(noisy, on="group_id", how="anti").sort("occurred_at")


def sessions(events: pl.DataFrame, min_length: int = 2) -> list[list[str]]:
    """Browsing visits as ordered product lists, consecutive repeats collapsed."""
    visits = (
        events.filter(pl.col("source") == "event")
        .sort("occurred_at")
        .group_by("group_id", maintain_order=True)
        .agg(pl.col("product_id"))
    )
    out: list[list[str]] = []
    for items in visits["product_id"].to_list():
        seq = [p for i, p in enumerate(items) if i == 0 or p != items[i - 1]]
        if len(seq) >= min_length:
            out.append(seq)
    return out
