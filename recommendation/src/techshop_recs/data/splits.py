"""Train/test splits for offline evaluation (docs/recommendations.md §8).

Time-based: train on everything before the cutoff, test on the following window. Evaluation never
sees the future, which is how the models are used.
"""

from __future__ import annotations

from dataclasses import dataclass
from datetime import timedelta

import polars as pl

TEST_WINDOW = timedelta(days=7)


@dataclass(frozen=True)
class Split:
    train: pl.DataFrame
    test: pl.DataFrame


def time_split(events: pl.DataFrame, window: timedelta = TEST_WINDOW) -> Split:
    if events.is_empty():
        return Split(events, events)
    end = events["occurred_at"].max()
    cutoff = end - window  # type: ignore[operator]
    return Split(
        train=events.filter(pl.col("occurred_at") <= cutoff),
        test=events.filter(pl.col("occurred_at") > cutoff),
    )


def leave_last_out(events: pl.DataFrame) -> Split:
    """Each subject's last interaction is the test item; the rest is training data."""
    personal = events.filter(pl.col("subject_id").is_not_null()).sort("occurred_at")
    last = personal.group_by("subject_id").agg(pl.all().last())
    test = last.select(personal.columns)
    train = personal.join(
        test.select("subject_id", "product_id", "occurred_at"),
        on=["subject_id", "product_id", "occurred_at"],
        how="anti",
    )
    return Split(train, test)
