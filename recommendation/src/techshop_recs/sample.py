"""Synthetic catalogue and interactions in Go's export shape (camelCase NDJSON rows).

Not real data. It has learnable structure so tests can check that models beat their baselines:
each shopper prefers one category and brand, visits browse along a chain of related products,
and phone orders often include a case of the same brand.
"""

from __future__ import annotations

import base64
import hashlib
import json
import random
import uuid
from datetime import datetime, timedelta
from pathlib import Path
from typing import Any

CATEGORIES = ["phones", "laptops", "cases", "audio", "chargers"]
BRANDS = ["Orbit", "Nova", "Kite", "Zenit"]
STATES = ["LA", "FC", "RI", "OY"]


def _uuid(rng: random.Random) -> str:
    return str(uuid.UUID(int=rng.getrandbits(128), version=4))


def _subject(n: int) -> str:
    return base64.urlsafe_b64encode(hashlib.sha256(f"s{n}".encode()).digest()).decode()[:32]


def catalogue(rng: random.Random, now: datetime, per_pair: int = 4) -> list[dict[str, Any]]:
    cats = {c: _uuid(rng) for c in CATEGORIES}
    rows = []
    for c in CATEGORIES:
        for b in BRANDS:
            for i in range(per_pair):
                rows.append(
                    {
                        "productId": _uuid(rng),
                        "categoryId": cats[c],
                        "categoryIds": [cats[c]],
                        "brand": b,
                        "title": f"{b} {c[:-1]} {i + 1}",
                        "attributes": {
                            "series": f"{b.lower()}-{i % 2}",
                            "tier": ["basic", "plus", "pro", "max"][i],
                        },
                        "priceKobo": rng.randint(5_000, 900_000) * 100,
                        "ratingAvg": round(rng.uniform(3.0, 5.0), 1),
                        "ratingCount": rng.randint(0, 80),
                        "inStock": rng.random() > 0.1,
                        "sellerTypes": ["first_party"] if rng.random() > 0.5 else ["business"],
                        "conditions": ["new"],
                        "createdAt": (now - timedelta(days=200)).isoformat(),
                    }
                )
    return rows


def interactions(
    rng: random.Random,
    products: list[dict[str, Any]],
    now: datetime,
    subjects: int = 300,
    days: int = 60,
) -> list[dict[str, Any]]:
    by_pair: dict[tuple[str, str], list[str]] = {}
    cat_name = {}
    for p in products:
        by_pair.setdefault((p["categoryId"], p["brand"]), []).append(p["productId"])
        cat_name[p["categoryId"]] = p["title"].split()[1]
    cat_ids = sorted({p["categoryId"] for p in products})
    case_cat = next(c for c in cat_ids if cat_name[c] == "case")
    rows: list[dict[str, Any]] = []

    def event(
        subject: str | None, group: str, kind: str, pid: str, when: datetime, source: str = "event"
    ) -> None:
        rows.append(
            {
                "subjectId": subject,
                "groupId": group,
                "event": kind,
                "productId": pid,
                "quantity": 1 if kind == "purchase" else 0,
                "occurredAt": when.replace(second=0, microsecond=0).isoformat(),
                "stateCode": rng.choice(STATES),
                "source": source,
            }
        )

    for n in range(subjects):
        subject = _subject(n) if n % 5 else None  # one in five never consented
        fav_cat, fav_brand = cat_ids[n % len(cat_ids)], BRANDS[(n // len(cat_ids)) % len(BRANDS)]
        for v in range(rng.randint(4, 9)):
            when = now - timedelta(days=rng.uniform(0, days))
            group = f"v{n}-{v}"
            cat = fav_cat if rng.random() < 0.8 else rng.choice(cat_ids)
            brand = fav_brand if rng.random() < 0.7 else rng.choice(BRANDS)
            chain = by_pair[(cat, brand)]
            start = rng.randrange(len(chain))
            for step in range(rng.randint(2, 5)):
                pid = chain[(start + step) % len(chain)]
                event(subject, group, "product_view", pid, when + timedelta(minutes=step))
                if rng.random() < 0.15:
                    event(
                        subject,
                        group,
                        "add_to_cart",
                        pid,
                        when + timedelta(minutes=step, seconds=30),
                    )
            if rng.random() < 0.35:
                order = f"o{n}-{v}"
                bought = chain[start]
                event(subject, order, "purchase", bought, when + timedelta(minutes=10), "order")
                if cat_name[cat] == "phone" and rng.random() < 0.8:
                    case = by_pair[(case_cat, brand)][start % len(by_pair[(case_cat, brand)])]
                    event(subject, order, "purchase", case, when + timedelta(minutes=10), "order")
    return rows


def generate(
    seed: int, now: datetime, subjects: int = 300
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    rng = random.Random(seed)
    products = catalogue(rng, now)
    return products, interactions(rng, products, now, subjects)


def write_sample(out: Path, seed: int, now: datetime) -> None:
    products, events = generate(seed, now)
    out.mkdir(parents=True, exist_ok=True)
    for name, rows in (("catalogue", products), ("interactions", events)):
        with (out / f"{name}.ndjson").open("w") as f:
            for r in rows:
                f.write(json.dumps(r) + "\n")
