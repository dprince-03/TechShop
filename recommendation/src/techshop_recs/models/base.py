"""Shared types for the generators.

Two shapes of output:
- item-to-item: product → ranked neighbours (similar, also viewed, bought together);
- personal: subject → ranked products ("for you").
"""

from __future__ import annotations

import heapq
import os
from dataclasses import dataclass
from datetime import datetime
from functools import cache
from pathlib import Path
from typing import Any

import numpy as np
import polars as pl
import yaml

# Source checkout: recommendation/configs. Images set RECS_CONFIG_DIR.
CONFIG_DIR = Path(
    os.environ.get("RECS_CONFIG_DIR", Path(__file__).resolve().parents[3] / "configs")
)

Ranked = list[tuple[str, float]]
Neighbours = dict[str, Ranked]


@dataclass(frozen=True)
class TrainingData:
    catalogue: pl.DataFrame
    events: pl.DataFrame  # cleaned interactions (data/sessions.clean)
    now: datetime

    @property
    def items(self) -> list[str]:
        return self.catalogue["product_id"].to_list()


@cache
def params(name: str) -> dict[str, Any]:
    """Hyper-parameters from configs/models/<name>.yaml."""
    path = CONFIG_DIR / "models" / f"{name}.yaml"
    data = yaml.safe_load(path.read_text()) if path.exists() else None
    return dict(data or {})


def top_k(
    scores: np.ndarray, k: int, exclude: int | None = None, min_score: float = 0.0
) -> list[tuple[int, float]]:
    """Indices of the k largest scores above min_score, best first."""
    if exclude is not None:
        scores = scores.copy()
        scores[exclude] = -np.inf
    k = min(k, scores.shape[0])
    if k <= 0:
        return []
    idx = np.argpartition(-scores, k - 1)[:k]
    pairs = [
        (int(i), float(scores[i])) for i in idx if scores[i] > min_score and np.isfinite(scores[i])
    ]
    return sorted(pairs, key=lambda p: (-p[1], p[0]))


def fuse(lists: list[Neighbours], k: int, c: float = 60.0) -> Neighbours:
    """Reciprocal rank fusion: combines several neighbour lists without calibrating their scores."""
    if len(lists) == 1:
        return {a: ns[:k] for a, ns in lists[0].items()}
    out: Neighbours = {}
    for anchor in set().union(*lists):
        acc: dict[str, float] = {}
        for lst in lists:
            for r, (n, _) in enumerate(lst.get(anchor, [])):
                acc[n] = acc.get(n, 0.0) + 1.0 / (c + r + 1)
        out[anchor] = heapq.nlargest(k, acc.items(), key=lambda p: (p[1], p[0]))
    return out
