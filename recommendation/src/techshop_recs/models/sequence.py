"""G9: SASRec, a small causal transformer over browsing visits (PyTorch, CPU).

Predicts the next product from the products viewed so far in a visit. It powers the live
service's /v1/score (Go sends the visit's products and the candidates). Gated until there are
many sessions, and only useful with the live service switched on.
"""

from __future__ import annotations

from pathlib import Path
from typing import Any

import numpy as np

from ..data.sessions import sessions
from ._torch import seed_everything
from .base import TrainingData, params


def _build(n_items: int, dims: int, max_len: int, blocks: int, heads: int, dropout: float) -> Any:
    import torch
    from torch import nn

    class SASRec(nn.Module):
        def __init__(self) -> None:
            super().__init__()
            self.item = nn.Embedding(n_items + 1, dims, padding_idx=0)
            self.pos = nn.Embedding(max_len, dims)
            layer = nn.TransformerEncoderLayer(dims, heads, dims * 2, dropout, batch_first=True)
            self.encoder = nn.TransformerEncoder(layer, blocks, enable_nested_tensor=False)
            self.norm = nn.LayerNorm(dims)
            self.register_buffer(
                "causal", torch.triu(torch.ones(max_len, max_len, dtype=torch.bool), 1)
            )

        def forward(self, seq: Any) -> Any:
            length = seq.shape[1]
            h = self.item(seq) + self.pos(torch.arange(length))
            h = self.encoder(
                h, mask=self.get_buffer("causal")[:length, :length], src_key_padding_mask=seq == 0
            )
            return self.norm(h)

        def logits(self, seq: Any) -> Any:
            return self.forward(seq) @ self.item.weight.T

    return SASRec()


class Sequence:
    name = "sequence"

    def __init__(self) -> None:
        p = params("sasrec")
        self.dims = int(p.get("dims", 64))
        self.max_len = int(p.get("max_len", 50))
        self.blocks = int(p.get("blocks", 2))
        self.heads = int(p.get("heads", 2))
        self.dropout = float(p.get("dropout", 0.2))
        self.epochs = int(p.get("epochs", 10))
        self.batch = int(p.get("batch_size", 128))
        self.lr = float(p.get("learning_rate", 0.001))
        self.seed = int(p.get("seed", 7))
        self.items: list[str] = []
        self.net: Any = None

    @property
    def _index(self) -> dict[str, int]:
        return {p: i + 1 for i, p in enumerate(self.items)}

    def _encode(self, products: list[str]) -> list[int]:
        idx = self._index
        return [idx[p] for p in products if p in idx][-self.max_len :]

    def fit(self, data: TrainingData) -> Sequence:
        import torch
        from torch import nn

        seed_everything(self.seed)
        self.items = data.items
        visits = [s for s in (self._encode(v) for v in sessions(data.events)) if len(s) >= 2]
        if not visits:
            return self
        net = _build(
            len(self.items), self.dims, self.max_len, self.blocks, self.heads, self.dropout
        )
        opt = torch.optim.Adam(net.parameters(), lr=self.lr)
        rng = np.random.default_rng(self.seed)
        net.train()
        for _ in range(self.epochs):
            order = rng.permutation(len(visits))
            for start in range(0, len(order), self.batch):
                chunk = [visits[i] for i in order[start : start + self.batch]]
                width = max(len(v) for v in chunk) - 1
                x = torch.zeros((len(chunk), width), dtype=torch.long)
                y = torch.zeros((len(chunk), width), dtype=torch.long)
                for i, v in enumerate(chunk):
                    x[i, : len(v) - 1] = torch.tensor(v[:-1])
                    y[i, : len(v) - 1] = torch.tensor(v[1:])
                loss = nn.functional.cross_entropy(
                    net.logits(x).reshape(-1, len(self.items) + 1), y.reshape(-1), ignore_index=0
                )
                opt.zero_grad()
                loss.backward()  # type: ignore[no-untyped-call]
                opt.step()
        net.eval()
        self.net = net
        return self

    def score(self, context: list[str], candidates: list[str]) -> dict[str, float]:
        """Next-item scores for candidates given the products viewed so far."""
        if self.net is None:
            return {}
        import torch

        seq = self._encode(context)
        idx = self._index
        known = [c for c in candidates if c in idx]
        if not seq or not known:
            return {}
        with torch.no_grad():
            last = self.net.logits(torch.tensor([seq]))[0, -1]
            values = last[[idx[c] for c in known]].tolist()
        return dict(zip(known, values, strict=True))

    def save(self, path: Path) -> None:
        import torch

        if self.net is None:
            return
        cfg = {
            "dims": self.dims,
            "max_len": self.max_len,
            "blocks": self.blocks,
            "heads": self.heads,
        }
        torch.save({"state": self.net.state_dict(), "items": self.items, "config": cfg}, path)

    @classmethod
    def load(cls, path: Path) -> Sequence:
        import torch

        blob = torch.load(path, weights_only=True)
        m = cls()
        m.items = list(blob["items"])
        cfg = blob["config"]
        m.dims, m.max_len, m.blocks, m.heads = (
            cfg["dims"],
            cfg["max_len"],
            cfg["blocks"],
            cfg["heads"],
        )
        m.net = _build(len(m.items), m.dims, m.max_len, m.blocks, m.heads, 0.0)
        m.net.load_state_dict(blob["state"])
        m.net.eval()
        return m
