"""Data thresholds and beat-the-baseline checks."""

from __future__ import annotations

from techshop_recs.gating import DataStats, baseline_gate, data_gate


def test_data_gate_explains_what_is_missing() -> None:
    d = data_gate("als", DataStats(users=10, interactions=60_000))
    assert not d.on and "users 10 < 5000" in d.reason and "interactions" not in d.reason
    assert data_gate("als", DataStats(users=5000, interactions=50_000)).on
    assert data_gate("popularity", DataStats()).on
    assert data_gate("ranker", DataStats(), ignore=True).on


def test_baseline_gate() -> None:
    beat = baseline_gate(
        data_gate("als", DataStats(users=9999, interactions=99_999)),
        {"ndcg": 0.3},
        {"ndcg": 0.2},
        100,
    )
    assert beat.on and "beats" in beat.reason
    lose = baseline_gate(
        data_gate("als", DataStats(users=9999, interactions=99_999)),
        {"ndcg": 0.2},
        {"ndcg": 0.2},
        100,
    )
    assert not lose.on and "does not beat" in lose.reason


def test_too_few_cases_only_day_one_models_ship() -> None:
    assert baseline_gate(
        data_gate("content", DataStats(products=100)), {"ndcg": 0}, {"ndcg": 0}, 3
    ).on
    stats = DataStats(users=9999, interactions=99_999)
    assert not baseline_gate(data_gate("als", stats), {"ndcg": 1}, {"ndcg": 0}, 3).on
