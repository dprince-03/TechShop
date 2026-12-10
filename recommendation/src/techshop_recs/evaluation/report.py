"""Offline evaluation protocols, and the markdown report written next to each run."""

from __future__ import annotations

from collections.abc import Callable
from typing import Any

import polars as pl

from ..data.sessions import sessions
from ..models.base import Neighbours, Ranked
from .metrics import K, evaluate

Cases = dict[str, tuple[list[str], set[str]]]


def item_cases(test: pl.DataFrame, neighbours: Neighbours, kind: str) -> Cases:
    """Item-to-item: for each test visit (or order), from each product, did the list contain the
    products that came after it (also viewed / similar) or with it (bought together)?"""
    cases: Cases = {}
    if kind == "bought_together":
        orders = (
            test.filter((pl.col("source") == "order") & (pl.col("event") == "purchase"))
            .group_by("group_id")
            .agg(pl.col("product_id").unique())
        )
        for g, items in zip(
            orders["group_id"].to_list(), orders["product_id"].to_list(), strict=True
        ):
            for a in items:
                rest = set(items) - {a}
                if rest:
                    cases[f"{g}:{a}"] = ([p for p, _ in neighbours.get(a, [])], rest)
        return cases
    for n, visit in enumerate(sessions(test)):
        for i, a in enumerate(visit[:-1]):
            later = set(visit[i + 1 :]) - {a}
            if later:
                cases[f"{n}:{i}"] = ([p for p, _ in neighbours.get(a, [])], later)
    return cases


def personal_cases(
    test: pl.DataFrame, train: pl.DataFrame, recommend: Callable[[str, set[str]], Ranked]
) -> Cases:
    """Personal: products a subject interacted with in the test window that they hadn't before."""
    seen = (
        train.filter(pl.col("subject_id").is_not_null())
        .group_by("subject_id")
        .agg(pl.col("product_id").unique())
    )
    history = dict(zip(seen["subject_id"].to_list(), seen["product_id"].to_list(), strict=True))
    future = (
        test.filter(pl.col("subject_id").is_not_null())
        .group_by("subject_id")
        .agg(pl.col("product_id").unique())
    )
    cases: Cases = {}
    for s, items in zip(
        future["subject_id"].to_list(), future["product_id"].to_list(), strict=True
    ):
        before = set(history.get(s, []))
        new = set(items) - before
        if before and new:  # cold subjects aren't what personal models are for
            cases[s] = ([p for p, _ in recommend(s, before)], new)
    return cases


def score(cases: Cases) -> dict[str, float]:
    return evaluate(cases, K)


def markdown(manifest: dict[str, Any]) -> str:
    lines = [
        f"# Recommendation run {manifest['version']}",
        "",
        f"Trained {manifest['trainedAt']}; data up to {manifest['dataCutoff']}; code {manifest['codeVersion']}.",
        "",
        "| Model | On | Reason | NDCG@8 | Baseline | Cases |",
        "|---|---|---|---|---|---|",
    ]
    for name, d in manifest["metrics"].get("models", {}).items():
        m, b = d.get("metrics", {}), d.get("baseline", {})
        lines.append(
            f"| {name} | {'yes' if d['on'] else 'no'} | {d['reason']} | "
            f"{m.get('ndcg', 0):.4f} | {b.get('ndcg', 0):.4f} | {int(m.get('cases', 0))} |"
        )
    lines += ["", "Rows: " + ", ".join(f"{k} {v}" for k, v in manifest["rowCounts"].items())]
    return "\n".join(lines) + "\n"
