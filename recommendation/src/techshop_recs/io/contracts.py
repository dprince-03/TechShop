"""Pydantic models mirroring the Go JSON contracts.

Exports (Go → Python): backend/internal/modules/recommendations/exporter.go.
Results (Python → Go, pulled by Go): importer.go. Live scoring: live.go.
Python applies Go's import rules before storing a result set, so a set is never rejected for
something we could have caught here.
"""

from __future__ import annotations

import math
import re
from datetime import datetime
from typing import Annotated, Any, Literal
from uuid import UUID

from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

VERSION_RE = re.compile(r"^[A-Za-z0-9._:-]{1,100}$")
SUBJECT_RE = re.compile(r"^[A-Za-z0-9_-]{16,64}$")
MAX_RANK = 1000
MIN_VECTOR_DIMS = 8
MAX_VECTOR_DIMS = 512

EventType = Literal[
    "product_view", "add_to_cart", "save", "begin_checkout", "purchase", "rec_click", "search_click"
]


class _In(BaseModel):
    """Export rows: tolerate fields Go adds later."""

    model_config = ConfigDict(populate_by_name=True, extra="ignore", frozen=True)


class _Out(BaseModel):
    model_config = ConfigDict(populate_by_name=True, extra="forbid", frozen=True)


class CatalogueRow(_In):
    product_id: UUID = Field(alias="productId")
    category_id: UUID = Field(alias="categoryId")
    category_ids: list[UUID] = Field(default_factory=list, alias="categoryIds")
    brand: str = ""
    title: str
    attributes: dict[str, Any] = Field(default_factory=dict)
    price_kobo: int | None = Field(default=None, alias="priceKobo")
    rating_avg: float = Field(default=0.0, alias="ratingAvg")
    rating_count: int = Field(default=0, alias="ratingCount")
    in_stock: bool = Field(default=False, alias="inStock")
    seller_types: list[str] = Field(default_factory=list, alias="sellerTypes")
    conditions: list[str] = Field(default_factory=list)
    created_at: datetime = Field(alias="createdAt")


class InteractionRow(_In):
    subject_id: str | None = Field(default=None, alias="subjectId")
    group_id: str = Field(alias="groupId")
    event: EventType
    product_id: UUID = Field(alias="productId")
    quantity: int = 0
    occurred_at: datetime = Field(alias="occurredAt")
    state_code: str | None = Field(default=None, alias="stateCode")
    source: Literal["event", "order"]


class ImpressionRow(_In):
    """One product a shelf showed a consenting signed-in shopper; clicked when they opened it."""

    list_id: str = Field(alias="listId")
    subject_id: str = Field(alias="subjectId")
    surface: str
    strategy: str | None = None
    product_id: UUID = Field(alias="productId")
    position: int = Field(ge=0)
    clicked: bool
    shown_at: datetime = Field(alias="shownAt")


def _finite(v: float) -> float:
    if not math.isfinite(v):
        raise ValueError("score must be finite")
    return v


Rank = Annotated[int, Field(ge=1, le=MAX_RANK)]


class ItemNeighbour(_Out):
    type: Literal["item_neighbour"] = "item_neighbour"
    kind: Literal["similar", "bought_together", "also_viewed"]
    product_id: UUID = Field(serialization_alias="productId")
    neighbour_product_id: UUID = Field(serialization_alias="neighbourProductId")
    score: float
    rank: Rank

    _score = field_validator("score")(_finite)

    @model_validator(mode="after")
    def _not_self(self) -> ItemNeighbour:
        if self.product_id == self.neighbour_product_id:
            raise ValueError("a product cannot be its own neighbour")
        return self


class Popularity(_Out):
    """Site-wide when neither category_id nor state_code is set; Go drops unknown ones."""

    type: Literal["popularity"] = "popularity"
    window: Literal["7d", "30d"]
    category_id: UUID | None = Field(default=None, serialization_alias="categoryId")
    state_code: str | None = Field(
        default=None, serialization_alias="stateCode", pattern=r"^[A-Z]{2}$"
    )
    product_id: UUID = Field(serialization_alias="productId")
    score: float
    rank: Rank

    _score = field_validator("score")(_finite)


class SubjectCandidate(_Out):
    type: Literal["subject_candidate"] = "subject_candidate"
    subject_id: str = Field(serialization_alias="subjectId", pattern=SUBJECT_RE.pattern)
    product_id: UUID = Field(serialization_alias="productId")
    score: float
    rank: Rank

    _score = field_validator("score")(_finite)


class ItemVector(_Out):
    type: Literal["item_vector"] = "item_vector"
    product_id: UUID = Field(serialization_alias="productId")
    vector: list[float] = Field(min_length=MIN_VECTOR_DIMS, max_length=MAX_VECTOR_DIMS)

    @field_validator("vector")
    @classmethod
    def _all_finite(cls, v: list[float]) -> list[float]:
        if not all(math.isfinite(x) for x in v):
            raise ValueError("vector values must be finite")
        return v


ResultRecord = ItemNeighbour | Popularity | SubjectCandidate | ItemVector


def to_line(record: ResultRecord) -> str:
    """One NDJSON line in Go's field names."""
    return record.model_dump_json(by_alias=True)


class Manifest(_Out):
    version: str = Field(pattern=VERSION_RE.pattern)
    trained_at: datetime = Field(serialization_alias="trainedAt")
    data_cutoff: datetime = Field(serialization_alias="dataCutoff")
    code_version: str = Field(serialization_alias="codeVersion")
    metrics: dict[str, Any]
    row_counts: dict[str, int] = Field(serialization_alias="rowCounts")

    @model_validator(mode="after")
    def _order(self) -> Manifest:
        if self.data_cutoff > self.trained_at:
            raise ValueError("dataCutoff cannot be after trainedAt")
        return self


class ScoreRequest(_In):
    surface: str = Field(max_length=40)
    subject_id: str | None = Field(default=None, alias="subjectId")
    context_product_ids: list[UUID] = Field(
        default_factory=list, alias="contextProductIds", max_length=50
    )
    candidate_product_ids: list[UUID] = Field(alias="candidateProductIds", max_length=500)


class Score(_Out):
    product_id: UUID = Field(serialization_alias="productId")
    score: float


class ScoreResponse(_Out):
    scores: list[Score]
