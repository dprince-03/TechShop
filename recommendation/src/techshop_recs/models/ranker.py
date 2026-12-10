"""R2: LightGBM LambdaMART ranker over the same features as R1.

Learns the weights R1 sets by hand, from labelled impressions: products a shelf showed a consenting
signed-in shopper, label 1 when they opened one (Go's /recs/export/impressions). It stays gated off
until enough labelled impressions exist (configs/gates.yaml), and replaces R1 only when it beats R1
offline.
"""

from __future__ import annotations

from typing import Any

import numpy as np
import polars as pl
from lightgbm import LGBMRanker

from ..features.ranking import FEATURES, matrix
from .base import Ranked, params
from .blender import rank_by


class Ranker:
    name = "ranker"

    def __init__(self) -> None:
        p = params(self.name)
        self.k = int(p.get("candidates", 50))
        self.model: Any = LGBMRanker(
            objective="lambdarank",
            n_estimators=int(p.get("n_estimators", 200)),
            learning_rate=float(p.get("learning_rate", 0.05)),
            num_leaves=int(p.get("num_leaves", 31)),
            min_child_samples=int(p.get("min_child_samples", 20)),
            random_state=int(p.get("seed", 7)),
            verbose=-1,
        )
        self.fitted = False

    def fit(self, rows: pl.DataFrame) -> Ranker:
        """`rows`: subject_id (one query per subject or impression list), FEATURES, label (0/1)."""
        rows = rows.sort("subject_id")
        groups = rows.group_by("subject_id", maintain_order=True).len()["len"].to_numpy()
        self.model.fit(matrix(rows), rows["label"].to_numpy(), group=groups)
        self.fitted = True
        return self

    def importance(self) -> dict[str, float]:
        if not self.fitted:
            return {}
        gains = np.asarray(self.model.booster_.feature_importance("gain"), dtype=float)
        total = float(gains.sum()) or 1.0
        return {f: float(g) / total for f, g in zip(FEATURES, gains, strict=True)}

    def rank(self, rows: pl.DataFrame) -> dict[str, Ranked]:
        scored = rows.with_columns(ranker=pl.Series(self.model.predict(matrix(rows))))
        return rank_by(scored, "ranker", self.k)
