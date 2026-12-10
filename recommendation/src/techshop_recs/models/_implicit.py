"""Shared wrapper for the `implicit` matrix-factorisation models (G5 ALS, G6 BPR)."""

from __future__ import annotations

from typing import Any

import numpy as np
from threadpoolctl import threadpool_limits

from ..features.interactions import Matrix, subject_item_matrix
from .base import Ranked, TrainingData


class ImplicitModel:
    """Fits on the consenting subject × item matrix; recommends unseen products per subject."""

    name = "implicit"

    def __init__(self) -> None:
        self.matrix: Matrix | None = None
        self.model: Any = None

    def _build(self) -> Any:
        raise NotImplementedError

    def fit(self, data: TrainingData) -> ImplicitModel:
        self.matrix = subject_item_matrix(data.events, data.items, data.now)
        if self.matrix.values.nnz == 0:
            return self
        # implicit warns (and slows down) when BLAS also runs its own threads.
        with threadpool_limits(1, "blas"):
            self.model = self._build()
            self.model.fit(self.matrix.values, show_progress=False)
        return self

    def recommend_all(self, k: int) -> dict[str, Ranked]:
        if self.model is None or self.matrix is None:
            return {}
        m = self.matrix
        ids = np.arange(len(m.subjects))
        items, scores = self.model.recommend(
            ids, m.values[ids], N=k, filter_already_liked_items=True
        )
        out: dict[str, Ranked] = {}
        for row, subject in enumerate(m.subjects):
            out[subject] = [
                (m.items[int(i)], float(s))
                for i, s in zip(items[row], scores[row], strict=True)
                if i >= 0 and np.isfinite(s)
            ]
        return out

    def item_vectors(self) -> np.ndarray | None:
        if self.model is None:
            return None
        return np.asarray(self.model.item_factors)
