"""Each generator on the synthetic data: sensible output and, where it applies, beating its baseline."""

from __future__ import annotations

import numpy as np
import polars as pl
import pytest

from techshop_recs.data.splits import time_split
from techshop_recs.evaluation.baselines import same_category_best_rated
from techshop_recs.evaluation.report import item_cases, personal_cases, score
from techshop_recs.features.ranking import FEATURES
from techshop_recs.models import _torch, item2vec
from techshop_recs.models.als import ALS
from techshop_recs.models.base import TrainingData, fuse, top_k
from techshop_recs.models.blender import Blender
from techshop_recs.models.bpr import BPR
from techshop_recs.models.content import Content
from techshop_recs.models.cooccurrence import Cooccurrence
from techshop_recs.models.popularity import Popularity
from techshop_recs.models.ranker import Ranker

needs_torch = pytest.mark.skipif(not _torch.available(), reason="torch not installed")
needs_gensim = pytest.mark.skipif(
    not item2vec.available(), reason="gensim not installed (no wheel for this Python)"
)


def category(cat: pl.DataFrame) -> dict[str, str]:
    return dict(zip(cat["product_id"].to_list(), cat["category_id"].to_list(), strict=True))


def test_top_k_and_fuse() -> None:
    assert top_k(np.array([0.1, 0.9, 0.5, -1.0]), 2) == [(1, 0.9), (2, 0.5)]
    assert top_k(np.array([0.1, 0.9]), 5, exclude=1) == [(0, 0.1)]
    fused = fuse([{"a": [("x", 1.0), ("y", 0.5)]}, {"a": [("y", 1.0)]}], k=2)
    assert [p for p, _ in fused["a"]] == ["y", "x"]


def test_popularity_windows_and_order(full: TrainingData) -> None:
    m = Popularity().fit(full)
    assert set(m.ranked) == {"7d", "30d"}
    scores = [s for _, s in m.ranked["30d"]]
    assert scores == sorted(scores, reverse=True) and scores[0] > 0
    top = m.ranked["30d"][0][0]
    assert top not in [p for p, _ in m.recommend({top}, 5)]


def test_content_neighbours_share_category(full: TrainingData) -> None:
    m = Content().fit(full)
    cat = category(full.catalogue)
    for anchor, ranked in m.neighbours.items():
        assert anchor not in [p for p, _ in ranked]
        assert cat[ranked[0][0]] == cat[anchor]


def test_bought_together_links_phones_to_cases(full: TrainingData) -> None:
    m = Cooccurrence("bought_together").fit(full)
    assert m.neighbours, "expected pairs with enough support"
    titles = dict(
        zip(full.catalogue["product_id"].to_list(), full.catalogue["title"].to_list(), strict=True)
    )
    phone = next(a for a in m.neighbours if " phone " in titles[a])
    assert " case " in titles[m.neighbours[phone][0][0]]


def test_also_viewed_beats_baseline(full: TrainingData, train: TrainingData) -> None:
    test = time_split(full.events).test
    trial = Cooccurrence("also_viewed").fit(train)
    ours = score(item_cases(test, trial.neighbours, "also_viewed"))
    base = score(item_cases(test, same_category_best_rated(full.catalogue), "also_viewed"))
    assert ours["ndcg"] > base["ndcg"]


@pytest.mark.parametrize("model", [ALS, BPR])
def test_matrix_factorisation_beats_popularity(
    model: type, full: TrainingData, train: TrainingData
) -> None:
    split = time_split(full.events)
    pop = Popularity().fit(train)
    lists = model().fit(train).recommend_all(50)
    assert lists and all(len(v) <= 50 for v in lists.values())
    ours = score(personal_cases(split.test, split.train, lambda s, _: lists.get(s, [])))
    base = score(personal_cases(split.test, split.train, lambda _, seen: pop.recommend(seen, 50)))
    assert ours["cases"] >= 20 and ours["ndcg"] > base["ndcg"]


def test_personal_models_skip_seen_items(full: TrainingData) -> None:
    lists = ALS().fit(full).recommend_all(10)
    personal = full.events.filter(pl.col("subject_id").is_not_null())
    seen = personal.group_by("subject_id").agg(pl.col("product_id").unique())
    for s, items in zip(seen["subject_id"].to_list(), seen["product_id"].to_list(), strict=True):
        assert not set(items) & {p for p, _ in lists.get(s, [])}


def test_blender_combines_sources(full: TrainingData) -> None:
    sources = {
        "als": {"s1": [("a", 2.0), ("b", 1.0)]},
        "popularity": {"s1": [("b", 9.0), ("c", 3.0)]},
    }
    catalogue = full.catalogue.head(3).with_columns(pl.Series("product_id", ["a", "b", "c"]))
    out = Blender().blend(TrainingData(catalogue, full.events, full.now), sources)
    assert out["s1"][0][0] == "a"  # ALS weighs more than popularity
    assert {p for p, _ in out["s1"]} == {"a", "b", "c"}


def test_ranker_learns_which_feature_matters() -> None:
    rng = np.random.default_rng(1)
    n = 2000
    rows = pl.DataFrame({f: rng.random(n) for f in FEATURES}).with_columns(
        subject_id=pl.Series([f"s{i // 20}" for i in range(n)]),
        product_id=pl.Series([f"p{i}" for i in range(n)]),
    )
    rows = rows.with_columns(label=(pl.col("src_bpr") > 0.8).cast(pl.Int32))
    ranker = Ranker().fit(rows)
    imp = ranker.importance()
    assert max(imp, key=lambda f: imp[f]) == "src_bpr"
    ranked = ranker.rank(rows)
    assert len(ranked["s0"]) == 20


@needs_gensim
def test_item2vec_vectors(full: TrainingData) -> None:
    m = item2vec.Item2Vec().fit(full)
    assert m.vectors and len(next(iter(m.vectors.values()))) == 32
    assert m.neighbours


@needs_torch
def test_two_tower_beats_popularity(full: TrainingData, train: TrainingData) -> None:
    from techshop_recs.models.two_tower import TwoTower

    split = time_split(full.events)
    pop = Popularity().fit(train)
    lists = TwoTower().fit(train).recommend_all(50)
    ours = score(personal_cases(split.test, split.train, lambda s, _: lists.get(s, [])))
    base = score(personal_cases(split.test, split.train, lambda _, seen: pop.recommend(seen, 50)))
    assert ours["ndcg"] > base["ndcg"]


@needs_torch
def test_sequence_scores_and_round_trips(full: TrainingData, tmp_path: object) -> None:
    from pathlib import Path

    from techshop_recs.models.sequence import Sequence

    m = Sequence().fit(full)
    items = full.items
    scores = m.score(items[:2], items[2:10] + ["unknown"])
    assert set(scores) == set(items[2:10])
    path = Path(str(tmp_path)) / "seq.pt"
    m.save(path)
    again = Sequence.load(path)
    assert again.score(items[:2], items[2:10]) == pytest.approx(scores)
