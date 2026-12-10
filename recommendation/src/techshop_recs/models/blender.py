"""R1: feature-weighted blend of the personal candidates (used until click logs exist for R2).

Each gated-on source proposes products per subject; scores are scaled per subject and source,
pivoted into features, and combined with transparent hand-set weights (configs/models/blender.yaml).
"""

from __future__ import annotations

import numpy as np
import polars as pl

from ..features.ranking import FEATURES, candidate_features, item_features, matrix
from .base import Ranked, TrainingData, params


def candidates_frame(sources: dict[str, dict[str, Ranked]]) -> pl.DataFrame:
    rows = [
        {"subject_id": subject, "product_id": product, "source": source, "score": score}
        for source, per_subject in sources.items()
        for subject, ranked in per_subject.items()
        for product, score in ranked
    ]
    schema = {
        "subject_id": pl.String,
        "product_id": pl.String,
        "source": pl.String,
        "score": pl.Float64,
    }
    return pl.DataFrame(rows, schema=schema)


class Blender:
    name = "blender"

    def __init__(self) -> None:
        p = params(self.name)
        w = p.get("weights", {})
        self.weights = np.array([float(w.get(f, 0.0)) for f in FEATURES], dtype=np.float32)
        self.k = int(p.get("candidates", 50))

    def blend(self, data: TrainingData, sources: dict[str, dict[str, Ranked]]) -> dict[str, Ranked]:
        rows = candidate_features(candidates_frame(sources), item_features(data.catalogue))
        if rows.is_empty():
            return {}
        rows = rows.with_columns(blend=pl.Series(matrix(rows) @ self.weights))
        return rank_by(rows, "blend", self.k)


def rank_by(rows: pl.DataFrame, column: str, k: int) -> dict[str, Ranked]:
    top = (
        rows.sort(["subject_id", column, "product_id"], descending=[False, True, False])
        .group_by("subject_id", maintain_order=True)
        .head(k)
    )
    out: dict[str, Ranked] = {}
    for (subject,), part in top.group_by("subject_id", maintain_order=True):
        out[str(subject)] = list(
            zip(part["product_id"].to_list(), part[column].to_list(), strict=True)
        )
    return out
