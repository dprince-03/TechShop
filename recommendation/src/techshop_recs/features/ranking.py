"""Feature rows for the blender (R1) and ranker (R2), one per (subject, candidate)."""

from __future__ import annotations

import numpy as np
import polars as pl

from .catalogue import bayesian_rating

# Order matters: R2 is trained on these columns in this order.
FEATURES = [
    "src_als",
    "src_bpr",
    "src_two_tower",
    "src_popularity",
    "rating",
    "in_stock",
    "log_price",
]


def item_features(catalogue: pl.DataFrame) -> pl.DataFrame:
    return catalogue.select(
        "product_id",
        rating=bayesian_rating(catalogue) / 5.0,
        in_stock=pl.col("in_stock").cast(pl.Float64),
        log_price=(pl.col("price_kobo").fill_null(0).cast(pl.Float64) + 1.0).log() / 20.0,
    )


def candidate_features(candidates: pl.DataFrame, items: pl.DataFrame) -> pl.DataFrame:
    """`candidates`: subject_id, product_id, source, score (source scores scaled 0..1 per subject).

    Pivots sources into columns (0 when a source didn't propose the item) and adds item features.
    """
    if candidates.is_empty():
        return pl.DataFrame(
            schema={"subject_id": pl.String, "product_id": pl.String}
            | dict.fromkeys(FEATURES, pl.Float64)
        )
    scaled = candidates.with_columns(
        score=pl.col("score")
        / pl.col("score").max().over("subject_id", "source").clip(lower_bound=1e-9)
    )
    wide = scaled.pivot(
        on="source", index=["subject_id", "product_id"], values="score", aggregate_function="max"
    )
    for col in FEATURES:
        src = col.removeprefix("src_")
        if col.startswith("src_") and src in wide.columns:
            wide = wide.rename({src: col})
    for col in FEATURES:
        if col.startswith("src_") and col not in wide.columns:
            wide = wide.with_columns(pl.lit(0.0).alias(col))
    out = wide.join(items, on="product_id", how="left").fill_null(0.0)
    return out.select("subject_id", "product_id", *FEATURES)


def matrix(rows: pl.DataFrame) -> np.ndarray:
    return rows.select(FEATURES).to_numpy().astype(np.float32)


def impression_rows(
    impressions: pl.DataFrame, candidates: pl.DataFrame, items: pl.DataFrame
) -> pl.DataFrame:
    """Training rows for R2: each shown product with its features and label (1 when opened).

    `candidates` is candidate_features() output: a source's score for a shown product the source
    didn't propose is 0. The list id goes in subject_id, so each shelf view is one ranking query.
    """
    src = [f for f in FEATURES if f.startswith("src_")]
    rows = impressions.join(
        candidates.select("subject_id", "product_id", *src),
        on=["subject_id", "product_id"],
        how="left",
    ).join(items, on="product_id", how="left")
    return rows.select(
        pl.col("list_id").alias("subject_id"),
        *(pl.col(f).fill_null(0.0).cast(pl.Float64) for f in FEATURES),
        "label",
    )
