"""G6: Bayesian personalised ranking (implicit library). Often orders the top of the list better."""

from __future__ import annotations

from typing import Any

from implicit.cpu.bpr import BayesianPersonalizedRanking

from ._implicit import ImplicitModel
from .base import params


class BPR(ImplicitModel):
    name = "bpr"

    def _build(self) -> Any:
        p = params(self.name)
        return BayesianPersonalizedRanking(
            factors=int(p.get("factors", 64)),
            learning_rate=float(p.get("learning_rate", 0.05)),
            regularization=float(p.get("regularization", 0.01)),
            iterations=int(p.get("iterations", 100)),
            random_state=int(p.get("seed", 7)),
        )
