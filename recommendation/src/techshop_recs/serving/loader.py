"""Loads the newest run's artifacts (item vectors, sequence model) for live scoring.

Checks for a newer run at most once a minute, so a nightly run is picked up without a restart.
"""

from __future__ import annotations

import logging
import threading
import time
from pathlib import Path
from typing import Any

import numpy as np

log = logging.getLogger(__name__)
RECHECK_SECONDS = 60.0


class Scorer:
    def __init__(self, version: str, vectors: dict[str, np.ndarray], sequence: Any = None) -> None:
        self.version = version
        self.vectors = vectors
        self.sequence = sequence

    @property
    def ready(self) -> bool:
        return bool(self.vectors) or self.sequence is not None

    def score(self, context: list[str], candidates: list[str]) -> dict[str, float]:
        """Sequence model when there is one; otherwise cosine to the mean of the context vectors.

        Candidates it knows nothing about are left out; Go keeps their order.
        """
        if self.sequence is not None:
            scores: dict[str, float] = self.sequence.score(context, candidates)
            if scores:
                return scores
        ctx = [self.vectors[p] for p in context if p in self.vectors]
        if not ctx:
            return {}
        centre = np.mean(ctx, axis=0)
        centre = centre / max(float(np.linalg.norm(centre)), 1e-9)
        out: dict[str, float] = {}
        for c in candidates:
            v = self.vectors.get(c)
            if v is not None:
                out[c] = float(v @ centre / max(float(np.linalg.norm(v)), 1e-9))
        return out


EMPTY = Scorer("", {})


def load_run(run_dir: Path) -> Scorer:
    vectors: dict[str, np.ndarray] = {}
    vec_file = run_dir / "vectors.npz"
    if vec_file.exists():
        with np.load(vec_file, allow_pickle=False) as data:
            vectors = {
                str(i): np.asarray(v, dtype=np.float32)
                for i, v in zip(data["ids"], data["vectors"], strict=True)
            }
    sequence = None
    seq_file = run_dir / "sequence.pt"
    if seq_file.exists():
        from ..models.sequence import Sequence

        sequence = Sequence.load(seq_file)
    return Scorer(run_dir.name, vectors, sequence)


class Loader:
    def __init__(self, artifact_dir: str | Path) -> None:
        self.runs = Path(artifact_dir) / "runs"
        self._scorer = EMPTY
        self._checked = 0.0
        self._lock = threading.Lock()

    def _newest(self) -> Path | None:
        if not self.runs.is_dir():
            return None
        done = [p for p in self.runs.iterdir() if p.is_dir() and (p / "manifest.json").exists()]
        return max(done, key=lambda p: p.name) if done else None

    def current(self) -> Scorer:
        if time.monotonic() - self._checked < RECHECK_SECONDS:
            return self._scorer
        with self._lock:
            self._checked = time.monotonic()
            newest = self._newest()
            if newest is not None and newest.name != self._scorer.version:
                try:
                    self._scorer = load_run(newest)
                    log.info("live scoring uses run %s", newest.name)
                except Exception:
                    log.exception(
                        "could not load run %s; keeping %s", newest.name, self._scorer.version
                    )
        return self._scorer
