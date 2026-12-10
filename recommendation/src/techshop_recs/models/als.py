"""G5: implicit-feedback ALS (implicit library). Personal "for you" candidates."""

from __future__ import annotations

from typing import Any

from implicit.cpu.als import AlternatingLeastSquares

from ._implicit import ImplicitModel
from .base import params


class ALS(ImplicitModel):
    name = "als"

    def _build(self) -> Any:
        p = params(self.name)
        return AlternatingLeastSquares(
            factors=int(p.get("factors", 64)),
            regularization=float(p.get("regularization", 0.05)),
            alpha=float(p.get("alpha", 20.0)),
            iterations=int(p.get("iterations", 20)),
            random_state=int(p.get("seed", 7)),
        )
