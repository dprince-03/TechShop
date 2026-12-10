"""Evaluation metrics on hand-checked examples."""

from __future__ import annotations

import math

import pytest

from techshop_recs.evaluation import metrics as m


def test_ranking_metrics() -> None:
    recs = ["a", "b", "c", "d"]
    rel = {"b", "z"}
    assert m.precision(recs, rel, k=4) == 0.25
    assert m.recall(recs, rel, k=4) == 0.5
    assert m.hit_rate(recs, rel, k=4) == 1.0
    assert m.hit_rate(recs, {"z"}, k=4) == 0.0
    # One hit at position 2 out of an ideal of two hits at positions 1 and 2.
    assert m.ndcg(recs, rel, k=4) == pytest.approx((1 / math.log2(3)) / (1 + 1 / math.log2(3)))
    assert m.ndcg(["b"], {"b"}, k=8) == 1.0
    assert m.ndcg([], set(), k=8) == 0.0


def test_evaluate_averages_cases() -> None:
    out = m.evaluate({"x": (["a"], {"a"}), "y": (["b"], {"a"})}, k=1)
    assert out["hit_rate"] == 0.5 and out["cases"] == 2.0
    assert m.evaluate({})["cases"] == 0.0


def test_list_quality_metrics() -> None:
    lists = [["a", "b"], ["a", "c"]]
    assert m.coverage(lists, 4) == 0.75
    assert m.diversity(lists, {"a": "x", "b": "x", "c": "y"}) == 0.75
    assert m.vendor_share(lists, {"a": True, "b": False, "c": False}) == 0.5
    # Rarer items are more novel.
    assert m.novelty([["rare"]], {"rare": 1, "common": 99}) > m.novelty(
        [["common"]], {"rare": 1, "common": 99}
    )
