"""G2: content similarity. TF-IDF over brand, category and spec tokens, cosine nearest neighbours.

Needs no behaviour data, so it covers brand-new products. Computed in row blocks so memory stays
flat as the catalogue grows (brute force is fine below ~100k products).
"""

from __future__ import annotations

import numpy as np
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.preprocessing import normalize

from ..features.catalogue import item_documents
from .base import Neighbours, TrainingData, params, top_k

BLOCK = 1024


class Content:
    name = "content"
    kind = "similar"

    def __init__(self) -> None:
        p = params(self.name)
        self.k = int(p.get("neighbours", 20))
        self.min_score = float(p.get("min_score", 0.05))
        self.neighbours: Neighbours = {}

    def fit(self, data: TrainingData) -> Content:
        items = data.items
        if len(items) < 2:
            return self
        docs = item_documents(data.catalogue)
        x = TfidfVectorizer(token_pattern=r"\S+", sublinear_tf=True, lowercase=False).fit_transform(
            docs
        )
        x = normalize(x)
        for start in range(0, len(items), BLOCK):
            sims = (x[start : start + BLOCK] @ x.T).toarray()
            for offset, row in enumerate(sims):
                i = start + offset
                best = top_k(np.asarray(row), self.k, exclude=i, min_score=self.min_score)
                self.neighbours[items[i]] = [(items[j], s) for j, s in best]
        return self
