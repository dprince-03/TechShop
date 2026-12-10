"""Exports → polars DataFrames. IDs stay strings (UUIDs and pseudonyms); times are UTC."""

from __future__ import annotations

import json
from collections.abc import Iterable

import polars as pl

from ..io.contracts import CatalogueRow, InteractionRow

CATALOGUE_SCHEMA = pl.Schema(
    {
        "product_id": pl.String(),
        "category_id": pl.String(),
        "brand": pl.String(),
        "title": pl.String(),
        "attributes": pl.String(),  # JSON object, flattened in features/catalogue.py
        "price_kobo": pl.Int64(),
        "rating_avg": pl.Float64(),
        "rating_count": pl.Int64(),
        "in_stock": pl.Boolean(),
        "first_party": pl.Boolean(),
        "created_at": pl.Datetime("us", "UTC"),
    }
)

INTERACTION_SCHEMA = pl.Schema(
    {
        "subject_id": pl.String(),
        "group_id": pl.String(),
        "event": pl.String(),
        "product_id": pl.String(),
        "quantity": pl.Int64(),
        "occurred_at": pl.Datetime("us", "UTC"),
        "state_code": pl.String(),
        "source": pl.String(),
    }
)


def catalogue_frame(rows: Iterable[CatalogueRow]) -> pl.DataFrame:
    data = [
        {
            "product_id": str(r.product_id),
            "category_id": str(r.category_id),
            "brand": r.brand,
            "title": r.title,
            "attributes": json.dumps(r.attributes, sort_keys=True),
            "price_kobo": r.price_kobo,
            "rating_avg": r.rating_avg,
            "rating_count": r.rating_count,
            "in_stock": r.in_stock,
            "first_party": "first_party" in r.seller_types,
            "created_at": r.created_at,
        }
        for r in rows
    ]
    return pl.DataFrame(data, schema=CATALOGUE_SCHEMA).unique("product_id", keep="last")


def interactions_frame(rows: Iterable[InteractionRow]) -> pl.DataFrame:
    data = [
        {
            "subject_id": r.subject_id,
            "group_id": r.group_id,
            "event": r.event,
            "product_id": str(r.product_id),
            "quantity": r.quantity,
            "occurred_at": r.occurred_at,
            "state_code": r.state_code,
            "source": r.source,
        }
        for r in rows
    ]
    return pl.DataFrame(data, schema=INTERACTION_SCHEMA)
