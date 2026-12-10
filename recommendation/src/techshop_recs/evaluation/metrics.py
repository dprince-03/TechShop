"""Ranking metrics at k (docs/recommendations.md §8). Each list is best-first."""

from __future__ import annotations

import math
from collections.abc import Mapping, Sequence

K = 8


def precision(recs: Sequence[str], relevant: set[str], k: int = K) -> float:
    return sum(1 for r in recs[:k] if r in relevant) / k


def recall(recs: Sequence[str], relevant: set[str], k: int = K) -> float:
    return sum(1 for r in recs[:k] if r in relevant) / len(relevant) if relevant else 0.0


def hit_rate(recs: Sequence[str], relevant: set[str], k: int = K) -> float:
    return 1.0 if any(r in relevant for r in recs[:k]) else 0.0


def ndcg(recs: Sequence[str], relevant: set[str], k: int = K) -> float:
    dcg = sum(1.0 / math.log2(i + 2) for i, r in enumerate(recs[:k]) if r in relevant)
    ideal = sum(1.0 / math.log2(i + 2) for i in range(min(len(relevant), k)))
    return dcg / ideal if ideal else 0.0


def evaluate(cases: Mapping[str, tuple[Sequence[str], set[str]]], k: int = K) -> dict[str, float]:
    """Means over cases; each case is (recommended, relevant)."""
    n = len(cases)
    if n == 0:
        return {"precision": 0.0, "recall": 0.0, "ndcg": 0.0, "hit_rate": 0.0, "cases": 0.0}
    totals = {"precision": 0.0, "recall": 0.0, "ndcg": 0.0, "hit_rate": 0.0}
    for recs, rel in cases.values():
        totals["precision"] += precision(recs, rel, k)
        totals["recall"] += recall(recs, rel, k)
        totals["ndcg"] += ndcg(recs, rel, k)
        totals["hit_rate"] += hit_rate(recs, rel, k)
    return {m: v / n for m, v in totals.items()} | {"cases": float(n)}


def coverage(lists: Sequence[Sequence[str]], catalogue_size: int, k: int = K) -> float:
    """Share of the catalogue that appears in at least one top-k list."""
    shown = {p for lst in lists for p in lst[:k]}
    return len(shown) / catalogue_size if catalogue_size else 0.0


def novelty(lists: Sequence[Sequence[str]], popularity: Mapping[str, float], k: int = K) -> float:
    """Mean self-information (-log2 of popularity share); higher means less obvious picks."""
    total = sum(popularity.values()) or 1.0
    scores = [
        -math.log2(max(popularity.get(p, 0.0), 1e-9) / total) for lst in lists for p in lst[:k]
    ]
    return sum(scores) / len(scores) if scores else 0.0


def diversity(lists: Sequence[Sequence[str]], category: Mapping[str, str], k: int = K) -> float:
    """Mean share of distinct categories within a list (1 = all different)."""
    shares = [len({category.get(p, p) for p in lst[:k]}) / len(lst[:k]) for lst in lists if lst]
    return sum(shares) / len(shares) if shares else 0.0


def vendor_share(
    lists: Sequence[Sequence[str]], first_party: Mapping[str, bool], k: int = K
) -> float:
    """Share of slots that go to marketplace vendors rather than TechShop's own stock (§7)."""
    slots = [p for lst in lists for p in lst[:k]]
    return sum(1 for p in slots if not first_party.get(p, False)) / len(slots) if slots else 0.0
