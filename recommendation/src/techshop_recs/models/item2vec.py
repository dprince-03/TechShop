"""G7: item2vec. Skip-gram word2vec over browsing visits (gensim) gives one vector per product.

Vectors go to Go for live session re-ranking; nearest neighbours feed the "similar" shelf.
gensim is imported when the model is used, so the rest of the package works without it.
"""

from __future__ import annotations

from typing import Any

import numpy as np

from ..data.sessions import sessions
from .base import Neighbours, TrainingData, params, top_k


def available() -> bool:
    try:
        import gensim  # noqa: F401
    except ImportError:
        return False
    return True


class Item2Vec:
    name = "item2vec"
    kind = "similar"

    def __init__(self) -> None:
        p = params(self.name)
        self.dims = int(p.get("dims", 32))
        self.window = int(p.get("window", 5))
        self.epochs = int(p.get("epochs", 20))
        self.min_count = int(p.get("min_count", 2))
        self.seed = int(p.get("seed", 7))
        self.k = int(p.get("neighbours", 20))
        self.vectors: dict[str, np.ndarray] = {}

    def fit(self, data: TrainingData) -> Item2Vec:
        from gensim.models import Word2Vec

        visits = sessions(data.events)
        if not visits:
            return self
        model: Any = Word2Vec(
            sentences=visits,
            vector_size=self.dims,
            window=self.window,
            min_count=self.min_count,
            sg=1,
            negative=10,
            epochs=self.epochs,
            seed=self.seed,
            workers=1,  # deterministic
        )
        self.vectors = {p: np.asarray(model.wv[p], dtype=np.float32) for p in model.wv.index_to_key}
        return self

    @property
    def neighbours(self) -> Neighbours:
        return neighbours_from_vectors(self.vectors, self.k)


def neighbours_from_vectors(
    vectors: dict[str, np.ndarray], k: int, min_score: float = 0.0
) -> Neighbours:
    if len(vectors) < 2:
        return {}
    ids = list(vectors)
    m = np.stack([vectors[i] for i in ids])
    m = m / np.clip(np.linalg.norm(m, axis=1, keepdims=True), 1e-9, None)
    sims = m @ m.T
    return {
        ids[i]: [(ids[j], s) for j, s in top_k(sims[i], k, exclude=i, min_score=min_score)]
        for i in range(len(ids))
    }
