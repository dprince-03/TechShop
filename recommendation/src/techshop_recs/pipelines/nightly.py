"""Nightly run: export → clean → train gated generators → evaluate → store the result set.

Every generator is fitted on the training window and compared with its baseline on the following
week; only the ones that pass are refitted on all data and exported. Go pulls the stored set from
this service's API (/v1/results/latest), checks it again and switches to it atomically.
"""

from __future__ import annotations

import json
import logging
import shutil
from collections.abc import Callable, Iterable, Iterator
from dataclasses import dataclass, field
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any, Protocol

import numpy as np
import polars as pl
from pydantic import ValidationError

from .. import __version__
from ..data.load import catalogue_frame, impressions_frame, interactions_frame, labelled_lists
from ..data.sessions import clean, sessions
from ..data.splits import time_split
from ..evaluation import metrics as qm
from ..evaluation.baselines import popularity_ranked, same_category_best_rated
from ..evaluation.report import Cases, item_cases, markdown, personal_cases, score
from ..features.ranking import candidate_features, impression_rows, item_features
from ..gating import DataStats, Decision, baseline_gate, data_gate
from ..io.api import ExportError
from ..io.contracts import (
    SUBJECT_RE,
    CatalogueRow,
    ImpressionRow,
    InteractionRow,
    ItemNeighbour,
    ItemVector,
    Manifest,
    Popularity,
    ResultRecord,
    SubjectCandidate,
    to_line,
)
from ..io.store import ResultStore
from ..models import _torch, item2vec
from ..models.als import ALS
from ..models.base import Neighbours, Ranked, TrainingData, fuse
from ..models.blender import Blender, candidates_frame
from ..models.bpr import BPR
from ..models.content import Content
from ..models.cooccurrence import Cooccurrence
from ..models.popularity import Popularity as PopularityModel
from ..models.ranker import Ranker

log = logging.getLogger(__name__)
PERSONAL_K = 50
NEIGHBOURS_K = 20


class Exports(Protocol):
    def catalogue(self) -> Iterator[CatalogueRow]: ...
    def interactions(
        self, since: datetime, until: datetime | None = None
    ) -> Iterator[InteractionRow]: ...
    def impressions(
        self, since: datetime, until: datetime | None = None
    ) -> Iterator[ImpressionRow]: ...


@dataclass
class Outcome:
    decisions: dict[str, Decision] = field(default_factory=dict)
    records: list[ResultRecord] = field(default_factory=list)
    dropped: int = 0
    quality: dict[str, dict[str, float]] = field(default_factory=dict)
    vectors: dict[str, np.ndarray] = field(default_factory=dict)
    sequence: Any = None  # models.sequence.Sequence when switched on


@dataclass(frozen=True)
class RunResult:
    manifest: Manifest
    report: str
    outcome: Outcome


class Trainer:
    def __init__(
        self,
        catalogue: pl.DataFrame,
        events: pl.DataFrame,
        now: datetime,
        ignore_gates: bool = False,
        impressions: pl.DataFrame | None = None,
    ) -> None:
        self.catalogue, self.events, self.now = catalogue, events, now
        live = catalogue.select("product_id")
        self.labelled = labelled_lists(
            (impressions if impressions is not None else impressions_frame([])).join(
                live, on="product_id", how="semi"
            )
        )
        self.ignore = ignore_gates
        self.split = time_split(events)
        self.train = TrainingData(catalogue, self.split.train, now)
        self.full = TrainingData(catalogue, events, now)
        self.stats = DataStats.of(catalogue, events, self.labelled)
        self.out = Outcome()

    # ---------- helpers ----------

    def _gate(self, name: str) -> Decision:
        d = data_gate(name, self.stats, self.ignore)
        self.out.decisions[name] = d
        return d

    def _judge(self, d: Decision, ours: Cases, base: Cases) -> bool:
        m, b = score(ours), score(base)
        if self.ignore:
            d.metrics, d.baseline = m, b
            return True
        return baseline_gate(d, m, b, len(ours)).on

    def _neighbour_records(self, kind: str, neighbours: Neighbours) -> None:
        for anchor, ranked in neighbours.items():
            for rank, (n, s) in enumerate(ranked[:NEIGHBOURS_K], start=1):
                row = {
                    "kind": kind,
                    "product_id": anchor,
                    "neighbour_product_id": n,
                    "score": s,
                    "rank": rank,
                }
                self._add(ItemNeighbour, row)

    def _add(self, kind: type[ResultRecord], fields: dict[str, Any]) -> None:
        """Validates against Go's import rules; a record Go would drop is counted, not stored."""
        try:
            self.out.records.append(kind.model_validate(fields))
        except ValidationError:
            self.out.dropped += 1

    # ---------- generators ----------

    def popularity(self) -> PopularityModel:
        self._gate("popularity")
        model = PopularityModel().fit(self.full)
        for window, ranked in model.ranked.items():
            for rank, (p, s) in enumerate(ranked, start=1):
                self._add(Popularity, {"window": window, "product_id": p, "score": s, "rank": rank})
        for key, groups in (("category_id", model.by_category), ("state_code", model.by_state)):
            for group, ranked in groups.items():
                for rank, (p, s) in enumerate(ranked, start=1):
                    row = {"window": "7d", key: group, "product_id": p, "score": s, "rank": rank}
                    self._add(Popularity, row)
        self.out.decisions["popularity"].reason = "always on (last fallback)"
        return model

    def similar(self) -> None:
        base = same_category_best_rated(self.catalogue)
        base_cases = item_cases(self.split.test, base, "similar")
        lists: list[Neighbours] = []
        d = self._gate("content")
        if d.on:
            content = Content().fit(self.full)  # needs no behaviour, so train and full are the same
            if self._judge(
                d, item_cases(self.split.test, content.neighbours, "similar"), base_cases
            ):
                lists.append(content.neighbours)
        d = self._gate("item2vec")
        if d.on and not item2vec.available():
            d.on, d.reason = False, "gensim is not installed"
        if d.on:
            trial = item2vec.Item2Vec().fit(self.train)
            if self._judge(d, item_cases(self.split.test, trial.neighbours, "similar"), base_cases):
                final = item2vec.Item2Vec().fit(self.full)
                lists.append(final.neighbours)
                self.out.vectors = final.vectors
        if lists:
            fused = fuse(lists, NEIGHBOURS_K)
            self._neighbour_records("similar", fused)
            self._quality("similar", list(fused.values()))
        for p, vec in self.out.vectors.items():
            self._add(ItemVector, {"product_id": p, "vector": [float(x) for x in vec]})

    def together(self, kind: str) -> None:
        popular = popularity_ranked(self.split.train.filter(pl.col("source") == "order"))
        base: Neighbours = {
            p: [x for x in popular if x[0] != p][:NEIGHBOURS_K] for p in self.full.items
        }
        if kind == "also_viewed":
            base = same_category_best_rated(self.catalogue)
        d = self._gate(kind)
        if not d.on:
            return
        trial = Cooccurrence(kind).fit(self.train)
        if self._judge(
            d,
            item_cases(self.split.test, trial.neighbours, kind),
            item_cases(self.split.test, base, kind),
        ):
            final = Cooccurrence(kind).fit(self.full)
            self._neighbour_records(kind, final.neighbours)
            self._quality(kind, list(final.neighbours.values()))

    def personal(self, popularity: PopularityModel) -> None:
        trial_pop = PopularityModel().fit(self.train)

        def baseline(_: str, seen: set[str]) -> Ranked:
            return trial_pop.recommend(seen, PERSONAL_K)

        base_cases = personal_cases(self.split.test, self.split.train, baseline)
        factories: dict[str, Callable[[], Any]] = {"als": ALS, "bpr": BPR}
        if _torch.available():
            from ..models.two_tower import TwoTower

            factories["two_tower"] = TwoTower
        trials: dict[str, dict[str, Ranked]] = {}
        finals: dict[str, dict[str, Ranked]] = {}
        for name in ("als", "bpr", "two_tower"):
            d = self._gate(name)
            if d.on and name not in factories:
                d.on, d.reason = False, "torch is not installed"
            if not d.on:
                continue
            lists = factories[name]().fit(self.train).recommend_all(PERSONAL_K)
            if self._judge(
                d, personal_cases(self.split.test, self.split.train, _lookup(lists)), base_cases
            ):
                trials[name] = lists
                finals[name] = factories[name]().fit(self.full).recommend_all(PERSONAL_K)

        blend = self.out.decisions.setdefault("blender", Decision("blender", bool(finals), ""))
        if not finals:
            blend.on, blend.reason = False, "no personal generator is switched on"
            d = self._gate("ranker")
            d.on, d.reason = False, "no personal generator to rank"
            return
        blender = Blender()
        trial_blend = blender.blend(
            self.train, trials | {"popularity": _popular_for(trials, trial_pop)}
        )
        blend.metrics = score(
            personal_cases(self.split.test, self.split.train, _lookup(trial_blend))
        )
        blend.baseline = score(base_cases)
        blend.reason = "blends " + ", ".join(sorted(finals))
        final_sources = finals | {"popularity": _popular_for(finals, popularity)}
        trial_sources = trials | {"popularity": _popular_for(trials, trial_pop)}
        blended = self._ranker(
            trial_sources,
            final_sources,
            personal_cases(self.split.test, self.split.train, _lookup(trial_blend)),
        ) or blender.blend(self.full, final_sources)
        if not blended:
            blend.on, blend.reason = False, "no consenting subjects to recommend for"
            return
        for subject, ranked in blended.items():
            if not SUBJECT_RE.match(subject):
                self.out.dropped += len(ranked)
                continue
            for rank, (p, s) in enumerate(ranked, start=1):
                row = {"subject_id": subject, "product_id": p, "score": s, "rank": rank}
                self._add(SubjectCandidate, row)
        self._quality("for_you", [[p for p, _ in r] for r in blended.values()])

    def _ranker(
        self,
        trial_sources: dict[str, dict[str, Ranked]],
        final_sources: dict[str, dict[str, Ranked]],
        blend_cases: Cases,
    ) -> dict[str, Ranked] | None:
        """R2: learns from labelled shelf impressions; replaces R1 only if it beats R1 offline."""
        d = self._gate("ranker")
        if d.on and self.labelled.is_empty():
            d.on, d.reason = False, "no labelled impressions yet; R1 ranks"
        if not d.on:
            return None
        items = item_features(self.catalogue)

        def features(sources: dict[str, dict[str, Ranked]]) -> pl.DataFrame:
            return candidate_features(candidates_frame(sources), items)

        def fitted(sources: dict[str, dict[str, Ranked]]) -> Ranker:
            return Ranker().fit(impression_rows(self.labelled, features(sources), items))

        trial = fitted(trial_sources).rank(features(trial_sources))
        ours = personal_cases(self.split.test, self.split.train, _lookup(trial))
        if not self._judge(d, ours, blend_cases):
            return None
        d.reason = f"learned from {self.labelled.height} labelled impressions; beats R1"
        return fitted(final_sources).rank(features(final_sources))

    def sequence(self) -> None:
        d = self._gate("sequence")
        if d.on and not _torch.available():
            d.on, d.reason = False, "torch is not installed"
        if not d.on:
            return
        from ..models.sequence import Sequence

        trial = Sequence().fit(self.train)
        items = self.full.items
        cases: Cases = {}
        for n, visit in enumerate(sessions(self.split.test)):
            for i in range(1, len(visit)):
                scores = trial.score(visit[:i], items)
                ranked = sorted(scores, key=lambda p: -scores[p])
                cases[f"{n}:{i}"] = (ranked, set(visit[i:]))
        base_list = [p for p, _ in popularity_ranked(self.split.train)]
        base: Cases = {k: (base_list, rel) for k, (_, rel) in cases.items()}
        if self._judge(d, cases, base):
            self.out.sequence = Sequence().fit(self.full)

    def _quality(self, shelf: str, lists: Iterable[Iterable[Any]]) -> None:
        ids = [[x[0] if isinstance(x, tuple) else x for x in lst] for lst in lists]
        pop = dict(popularity_ranked(self.events))
        cats = dict(
            zip(
                self.catalogue["product_id"].to_list(),
                self.catalogue["category_id"].to_list(),
                strict=True,
            )
        )
        fp = dict(
            zip(
                self.catalogue["product_id"].to_list(),
                self.catalogue["first_party"].to_list(),
                strict=True,
            )
        )
        self.out.quality[shelf] = {
            "coverage": qm.coverage(ids, self.catalogue.height),
            "novelty": qm.novelty(ids, pop),
            "diversity": qm.diversity(ids, cats),
            "vendor_share": qm.vendor_share(ids, fp),
        }

    def run(self) -> Outcome:
        pop = self.popularity()
        self.similar()
        self.together("bought_together")
        self.together("also_viewed")
        self.personal(pop)
        self.sequence()
        return self.out


def _lookup(lists: dict[str, Ranked]) -> Callable[[str, set[str]], Ranked]:
    return lambda subject, _seen: lists.get(subject, [])


def _popular_for(
    sources: dict[str, dict[str, Ranked]], model: PopularityModel
) -> dict[str, Ranked]:
    """Popularity as one more blended source, for the subjects the personal models cover."""
    subjects = set().union(*(s.keys() for s in sources.values()))
    return {s: model.recommend(set(), PERSONAL_K) for s in subjects}


def build_manifest(outcome: Outcome, stats: DataStats, data_cutoff: datetime) -> Manifest:
    trained_at = datetime.now(UTC).replace(microsecond=0)
    counts: dict[str, int] = {}
    for r in outcome.records:
        counts[r.type] = counts.get(r.type, 0) + 1
    return Manifest(
        version=trained_at.strftime("%Y%m%dT%H%M%SZ"),
        trained_at=trained_at,
        data_cutoff=min(data_cutoff, trained_at),
        code_version=__version__,
        metrics={
            "models": {n: d.as_dict() for n, d in outcome.decisions.items()},
            "quality": outcome.quality,
            "data": stats.as_dict(),
            "droppedRecords": outcome.dropped,
        },
        row_counts=counts,
    )


def save_artifacts(
    root: Path, manifest: Manifest, report: str, outcome: Outcome, keep: int
) -> Path:
    """Model files for the live service, plus the manifest and report, under runs/<version>."""
    runs = root / "runs"
    run_dir = runs / manifest.version
    run_dir.mkdir(parents=True, exist_ok=True)
    (run_dir / "manifest.json").write_text(manifest.model_dump_json(by_alias=True, indent=2))
    (run_dir / "report.md").write_text(report)
    if outcome.vectors:
        ids = list(outcome.vectors)
        np.savez(
            run_dir / "vectors.npz",
            ids=np.array(ids),
            vectors=np.stack([outcome.vectors[i] for i in ids]),
        )
    if outcome.sequence is not None:
        outcome.sequence.save(run_dir / "sequence.pt")
    for old in sorted((p for p in runs.iterdir() if p.is_dir()), key=lambda p: p.name)[:-keep]:
        shutil.rmtree(old, ignore_errors=True)
    return run_dir


def train_and_store(
    catalogue: pl.DataFrame,
    events: pl.DataFrame,
    store: ResultStore,
    artifact_dir: Path,
    now: datetime,
    keep: int = 7,
    ignore_gates: bool = False,
    impressions: pl.DataFrame | None = None,
) -> RunResult:
    trainer = Trainer(catalogue, events, now, ignore_gates, impressions)
    outcome = trainer.run()
    cutoff = events["occurred_at"].max() if not events.is_empty() else now
    manifest = build_manifest(outcome, trainer.stats, cutoff)  # type: ignore[arg-type]
    report = markdown(json.loads(manifest.model_dump_json(by_alias=True)))
    store.save(manifest, (to_line(r) for r in outcome.records))
    save_artifacts(artifact_dir, manifest, report, outcome, keep)
    log.info("stored result set %s: %s", manifest.version, manifest.row_counts)
    return RunResult(manifest, report, outcome)


def run(
    exports: Exports,
    store: ResultStore,
    artifact_dir: Path,
    history_days: int = 180,
    keep: int = 7,
    ignore_gates: bool = False,
    now: datetime | None = None,
) -> RunResult:
    now = now or datetime.now(UTC)
    catalogue = catalogue_frame(exports.catalogue())
    raw = interactions_frame(
        exports.interactions(since=now - timedelta(days=history_days), until=now)
    )
    events = clean(raw, catalogue)
    impressions = _impressions(exports, now - timedelta(days=history_days), now)
    log.info(
        "exports: %d products, %d interactions (%d after cleaning), %d impressions",
        catalogue.height,
        raw.height,
        events.height,
        impressions.height,
    )
    return train_and_store(
        catalogue, events, store, artifact_dir, now, keep, ignore_gates, impressions
    )


def _impressions(exports: Exports, since: datetime, until: datetime) -> pl.DataFrame:
    """Impressions only feed the optional ranker: a failed export means R1 ranks, not a failed run."""
    try:
        return impressions_frame(exports.impressions(since=since, until=until))
    except ExportError as e:
        log.warning("impressions export failed, the ranker stays off: %s", e)
        return impressions_frame([])
