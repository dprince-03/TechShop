"""Shared synthetic data (techshop_recs.sample): not real data, but with learnable structure."""

from __future__ import annotations

from datetime import UTC, datetime
from typing import Any

import polars as pl
import pytest

from techshop_recs.data.load import catalogue_frame, interactions_frame
from techshop_recs.data.sessions import clean
from techshop_recs.data.splits import time_split
from techshop_recs.io.contracts import CatalogueRow, InteractionRow
from techshop_recs.models.base import TrainingData
from techshop_recs.sample import generate

NOW = datetime(2026, 12, 1, 12, 0, tzinfo=UTC)


@pytest.fixture(scope="session")
def raw() -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    return generate(7, NOW)


@pytest.fixture(scope="session")
def catalogue(raw: tuple[list[dict[str, Any]], list[dict[str, Any]]]) -> pl.DataFrame:
    return catalogue_frame(CatalogueRow.model_validate(r) for r in raw[0])


@pytest.fixture(scope="session")
def events(
    raw: tuple[list[dict[str, Any]], list[dict[str, Any]]], catalogue: pl.DataFrame
) -> pl.DataFrame:
    return clean(interactions_frame(InteractionRow.model_validate(r) for r in raw[1]), catalogue)


@pytest.fixture(scope="session")
def full(catalogue: pl.DataFrame, events: pl.DataFrame) -> TrainingData:
    return TrainingData(catalogue, events, NOW)


@pytest.fixture(scope="session")
def train(catalogue: pl.DataFrame, events: pl.DataFrame) -> TrainingData:
    return TrainingData(catalogue, time_split(events).train, NOW)
