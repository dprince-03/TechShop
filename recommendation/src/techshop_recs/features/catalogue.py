"""Item text for content similarity: brand, category and spec values as tokens."""

from __future__ import annotations

import json
import re

import polars as pl

_TOKEN = re.compile(r"[^a-z0-9.]+")


def _norm(s: str) -> str:
    return _TOKEN.sub("_", s.strip().lower()).strip("_")


def _spec_tokens(attributes: str) -> list[str]:
    try:
        attrs = json.loads(attributes) if attributes else {}
    except json.JSONDecodeError:
        return []
    out: list[str] = []
    for key, value in sorted(attrs.items()):
        values = value if isinstance(value, list) else [value]
        out.extend(f"{_norm(key)}={_norm(str(v))}" for v in values if v not in (None, ""))
    return out


def item_documents(catalogue: pl.DataFrame) -> list[str]:
    """One space-separated document per product, in catalogue row order.

    Category and brand are repeated so they outweigh any single spec value.
    """
    docs = []
    for row in catalogue.iter_rows(named=True):
        tokens = [f"cat={row['category_id']}"] * 3
        if row["brand"]:
            tokens += [f"brand={_norm(row['brand'])}"] * 2
        tokens += _spec_tokens(row["attributes"])
        tokens += [f"w={w}" for w in _norm(row["title"]).split("_") if len(w) > 2]
        docs.append(" ".join(tokens))
    return docs


def bayesian_rating(catalogue: pl.DataFrame, prior_weight: float = 5.0) -> pl.Series:
    """Rating pulled toward the catalogue mean when there are few reviews."""
    rated = catalogue.filter(pl.col("rating_count") > 0)
    mean = float(rated["rating_avg"].mean()) if not rated.is_empty() else 0.0  # type: ignore[arg-type]
    n = catalogue["rating_count"].cast(pl.Float64)
    return ((catalogue["rating_avg"] * n + mean * prior_weight) / (n + prior_weight)).alias(
        "rating_bayes"
    )
