"""G4: products that appear together, in orders (bought together) or visits (also viewed).

Score = lift shrunk toward 0 for rare pairs: lift · n / (n + shrinkage), with a minimum support,
so two products bought together once don't outrank a well-established pairing.
"""

from __future__ import annotations

import polars as pl

from .base import Neighbours, TrainingData, params

# Very large baskets or visits say little about pairs and grow quadratically; they are skipped.
MAX_GROUP = 50


class Cooccurrence:
    name = "cooccurrence"

    def __init__(self, kind: str) -> None:
        if kind not in ("bought_together", "also_viewed"):
            raise ValueError(kind)
        self.kind = kind
        p = params(self.name)
        self.min_support = int(p.get("min_support", 3))
        self.shrinkage = float(p.get("shrinkage", 5.0))
        self.k = int(p.get("neighbours", 20))
        self.neighbours: Neighbours = {}

    def _groups(self, events: pl.DataFrame) -> pl.DataFrame:
        if self.kind == "bought_together":
            rows = events.filter((pl.col("source") == "order") & (pl.col("event") == "purchase"))
        else:
            rows = events.filter(
                (pl.col("source") == "event") & (pl.col("event") == "product_view")
            )
        rows = rows.select("group_id", "product_id").unique()
        sizes = rows.group_by("group_id").len()
        keep = sizes.filter((pl.col("len") >= 2) & (pl.col("len") <= MAX_GROUP)).select("group_id")
        return rows.join(keep, on="group_id", how="semi")

    def fit(self, data: TrainingData) -> Cooccurrence:
        groups = self._groups(data.events)
        if groups.is_empty():
            return self
        total = groups["group_id"].n_unique()
        counts = groups.group_by("product_id").agg(n=pl.len())
        pairs = (
            groups.join(groups, on="group_id", suffix="_b")
            .filter(pl.col("product_id") != pl.col("product_id_b"))
            .group_by("product_id", "product_id_b")
            .agg(n_ab=pl.len())
            .filter(pl.col("n_ab") >= self.min_support)
            .join(counts, on="product_id")
            .join(counts.rename({"product_id": "product_id_b", "n": "n_b"}), on="product_id_b")
            .with_columns(
                score=(pl.col("n_ab") * total / (pl.col("n") * pl.col("n_b")))
                * (pl.col("n_ab") / (pl.col("n_ab") + self.shrinkage))
            )
            .sort(["product_id", "score", "product_id_b"], descending=[False, True, False])
            .group_by("product_id", maintain_order=True)
            .head(self.k)
        )
        for (anchor,), part in pairs.group_by("product_id", maintain_order=True):
            self.neighbours[str(anchor)] = list(
                zip(part["product_id_b"].to_list(), part["score"].to_list(), strict=True)
            )
        return self

    def group_count(self, events: pl.DataFrame) -> int:
        return int(self._groups(events)["group_id"].n_unique())
