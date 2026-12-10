"""The Postgres result store against a real recs-postgres (set RECS_TEST_DATABASE_URL to run)."""

from __future__ import annotations

import os
from datetime import UTC, datetime

import pytest

from techshop_recs.io.contracts import Manifest

URL = os.environ.get("RECS_TEST_DATABASE_URL", "")
pytestmark = pytest.mark.skipif(not URL, reason="RECS_TEST_DATABASE_URL not set")


def test_save_latest_records_and_prune() -> None:
    from techshop_recs.io.store import PgResultStore

    store = PgResultStore(URL, keep=2)
    assert store.ping()
    now = datetime.now(UTC)
    versions = [f"pgtest-{now.timestamp():.0f}-{i}" for i in range(3)]
    for v in versions:
        m = Manifest(
            version=v,
            trained_at=now,
            data_cutoff=now,
            code_version="t",
            metrics={},
            row_counts={"x": 2},
        )
        store.save(m, [f'{{"n":1,"v":"{v}"}}', f'{{"n":2,"v":"{v}"}}'])
    latest = store.latest()
    assert latest is not None and latest["version"] == versions[-1]
    assert list(store.records(versions[-1]) or []) == [
        f'{{"n":1,"v":"{versions[-1]}"}}',
        f'{{"n":2,"v":"{versions[-1]}"}}',
    ]
    assert store.records(versions[0]) is None  # pruned: only the last two are kept
    assert store.records("no/such") is None
