"""G8: two-tower retrieval (PyTorch, CPU).

Item tower: product, category and brand embeddings. Subject tower: an MLP over the mean of the
item vectors in the subject's history. Trained to put the next item a subject interacted with
above the other items in the batch (in-batch softmax). Gated until there are many active users.
"""

from __future__ import annotations

from typing import Any

import numpy as np
import polars as pl

from ._torch import seed_everything
from .base import Ranked, TrainingData, params, top_k

MAX_HISTORY = 50


def _index(values: list[str]) -> dict[str, int]:
    return {v: i + 1 for i, v in enumerate(sorted(set(values)))}  # 0 = unknown / padding


class TwoTower:
    name = "two_tower"

    def __init__(self) -> None:
        p = params(self.name)
        self.dims = int(p.get("dims", 32))
        self.epochs = int(p.get("epochs", 5))
        self.batch = int(p.get("batch_size", 256))
        self.lr = float(p.get("learning_rate", 0.005))
        self.temperature = float(p.get("temperature", 0.1))
        self.seed = int(p.get("seed", 7))
        self.items: list[str] = []
        self.histories: dict[str, list[int]] = {}
        self.net: Any = None
        self._item_vecs: np.ndarray | None = None

    def _histories(self, events: pl.DataFrame, idx: dict[str, int]) -> dict[str, list[int]]:
        personal = events.filter(pl.col("subject_id").is_not_null()).sort("occurred_at")
        grouped = personal.group_by("subject_id", maintain_order=True).agg(pl.col("product_id"))
        out: dict[str, list[int]] = {}
        for s, items in zip(
            grouped["subject_id"].to_list(), grouped["product_id"].to_list(), strict=True
        ):
            seq = [idx[p] for p in items if p in idx]
            if seq:
                out[s] = seq[-MAX_HISTORY * 4 :]
        return out

    def fit(self, data: TrainingData) -> TwoTower:
        import torch
        from torch import nn

        seed_everything(self.seed)
        cat = data.catalogue
        self.items = data.items
        item_idx = {p: i for i, p in enumerate(self.items)}
        cats, brands = _index(cat["category_id"].to_list()), _index(cat["brand"].to_list())
        cat_ids = torch.tensor([cats[c] for c in cat["category_id"].to_list()])
        brand_ids = torch.tensor([brands[b] for b in cat["brand"].to_list()])
        self.histories = self._histories(data.events, item_idx)

        # (history prefix, next item) pairs, one per subject position.
        pairs: list[tuple[list[int], int]] = []
        for seq in self.histories.values():
            for t in range(1, len(seq)):
                pairs.append((seq[max(0, t - MAX_HISTORY) : t], seq[t]))
        if not pairs:
            return self

        d = self.dims

        class Net(nn.Module):
            def __init__(self) -> None:
                super().__init__()
                self.item = nn.Embedding(len(item_idx), d)
                self.cat = nn.Embedding(len(cats) + 1, d)
                self.brand = nn.Embedding(len(brands) + 1, d)
                self.user = nn.Sequential(nn.Linear(d, d), nn.ReLU(), nn.Linear(d, d))

            def items_out(self, ids: Any) -> Any:
                v = self.item(ids) + self.cat(cat_ids[ids]) + self.brand(brand_ids[ids])
                return nn.functional.normalize(v, dim=-1)

            def users_out(self, hist: Any, mask: Any) -> Any:
                v = self.items_out(hist) * mask.unsqueeze(-1)
                mean = v.sum(1) / mask.sum(1, keepdim=True).clamp(min=1)
                return nn.functional.normalize(self.user(mean), dim=-1)

        net = Net()
        opt = torch.optim.Adam(net.parameters(), lr=self.lr)
        rng = np.random.default_rng(self.seed)
        for _ in range(self.epochs):
            order = rng.permutation(len(pairs))
            for start in range(0, len(order), self.batch):
                chunk = [pairs[i] for i in order[start : start + self.batch]]
                hist, mask = _pad([h for h, _ in chunk])
                target = torch.tensor([t for _, t in chunk])
                logits = net.users_out(hist, mask) @ net.items_out(target).T / self.temperature
                loss = nn.functional.cross_entropy(logits, torch.arange(len(chunk)))
                opt.zero_grad()
                loss.backward()  # type: ignore[no-untyped-call]
                opt.step()
        net.eval()
        self.net = net
        with torch.no_grad():
            self._item_vecs = net.items_out(torch.arange(len(self.items))).numpy()
        return self

    def recommend_all(self, k: int) -> dict[str, Ranked]:
        if self.net is None or self._item_vecs is None:
            return {}
        import torch

        out: dict[str, Ranked] = {}
        with torch.no_grad():
            for subject, seq in self.histories.items():
                hist, mask = _pad([seq[-MAX_HISTORY:]])
                u = self.net.users_out(hist, mask).numpy()[0]
                scores = self._item_vecs @ u
                scores[list(set(seq))] = -np.inf
                out[subject] = [(self.items[i], s) for i, s in top_k(scores, k, min_score=-1.0)]
        return out


def _pad(seqs: list[list[int]]) -> tuple[Any, Any]:
    import torch

    width = max(len(s) for s in seqs)
    hist = torch.zeros((len(seqs), width), dtype=torch.long)
    mask = torch.zeros((len(seqs), width))
    for i, s in enumerate(seqs):
        hist[i, : len(s)] = torch.tensor(s)
        mask[i, : len(s)] = 1.0
    return hist, mask
