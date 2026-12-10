"""The API Go calls: bearer token, results contract, live scoring and its latency budget."""

from __future__ import annotations

import time
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

import numpy as np
import pytest
from fastapi.testclient import TestClient

from techshop_recs.io.contracts import Manifest
from techshop_recs.io.store import FileResultStore
from techshop_recs.serving import loader
from techshop_recs.serving.app import create_app

TOKEN = "t" * 40
AUTH = {"Authorization": f"Bearer {TOKEN}"}


@pytest.fixture
def setup(tmp_path: Path) -> tuple[TestClient, FileResultStore, Path]:
    store = FileResultStore(tmp_path)
    return TestClient(create_app(store, tmp_path, TOKEN)), store, tmp_path


def manifest(version: str) -> Manifest:
    now = datetime.now(UTC)
    return Manifest(
        version=version,
        trained_at=now,
        data_cutoff=now,
        code_version="t",
        metrics={},
        row_counts={"popularity": 2},
    )


def test_health_and_auth(setup: Any) -> None:
    c, _, _ = setup
    assert c.get("/health").status_code == 200 and c.get("/ready").status_code == 200
    assert c.get("/v1/results/latest").status_code == 401
    assert c.get("/v1/results/latest", headers={"Authorization": "Bearer wrong"}).status_code == 401
    assert c.get("/docs").status_code == 404  # no public API docs on an internal service


def test_no_token_configured_lets_nobody_in(tmp_path: Path) -> None:
    c = TestClient(create_app(FileResultStore(tmp_path), tmp_path, ""))
    assert c.get("/v1/results/latest", headers={"Authorization": "Bearer "}).status_code == 401


def test_results_contract(setup: Any) -> None:
    c, store, _ = setup
    assert c.get("/v1/results/latest", headers=AUTH).status_code == 204
    store.save(manifest("v1"), ['{"type":"popularity","a":1}', '{"type":"popularity","a":2}'])
    r = c.get("/v1/results/latest", headers=AUTH)
    assert r.status_code == 200 and r.json()["version"] == "v1" and "trainedAt" in r.json()
    rec = c.get("/v1/results/v1/records", headers=AUTH)
    assert rec.status_code == 200 and rec.headers["content-type"].startswith("application/x-ndjson")
    assert rec.text.splitlines() == ['{"type":"popularity","a":1}', '{"type":"popularity","a":2}']
    assert c.get("/v1/results/nope/records", headers=AUTH).status_code == 404
    assert c.get("/v1/results/..%2F..%2Fetc/records", headers=AUTH).status_code == 404


def test_score_without_a_model_is_503(setup: Any) -> None:
    c, _, _ = setup
    body = {"surface": "home_for_you", "contextProductIds": [], "candidateProductIds": []}
    assert c.post("/v1/score", json=body, headers=AUTH).status_code == 503


def test_score_with_vectors_and_latency_budget(setup: Any, monkeypatch: pytest.MonkeyPatch) -> None:
    c, _, root = setup
    monkeypatch.setattr(loader, "RECHECK_SECONDS", 0.0)
    run_dir = root / "runs" / "v1"
    run_dir.mkdir(parents=True)
    (run_dir / "manifest.json").write_text("{}")
    rng = np.random.default_rng(0)
    ids = [f"00000000-0000-4000-8000-{i:012d}" for i in range(300)]
    vecs = rng.normal(size=(300, 32)).astype(np.float32)
    vecs[1] = vecs[0] + 0.01  # product 1 is almost the same as product 0
    np.savez(run_dir / "vectors.npz", ids=np.array(ids), vectors=vecs)
    body = {
        "surface": "pdp_similar",
        "contextProductIds": [ids[0]],
        "candidateProductIds": ids[1:201],
    }
    r = c.post("/v1/score", json=body, headers=AUTH)
    assert r.status_code == 200
    scores = {s["productId"]: s["score"] for s in r.json()["scores"]}
    assert len(scores) == 200 and max(scores, key=lambda p: scores[p]) == ids[1]
    start = time.perf_counter()
    for _ in range(20):
        c.post("/v1/score", json=body, headers=AUTH)
    assert (time.perf_counter() - start) / 20 < 0.08, "Go waits at most 80 ms"
    too_many = body | {"candidateProductIds": ids * 2}
    assert c.post("/v1/score", json=too_many, headers=AUTH).status_code == 422
