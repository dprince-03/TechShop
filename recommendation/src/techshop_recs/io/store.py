"""Where finished result sets wait for Go to pull them.

- PgResultStore: the recommender's own Postgres (recs-postgres). Used outside development.
- FileResultStore: files under artifact_dir. Development and tests.

A set becomes visible to /v1/results/latest only after all its records are written, so Go never
pulls half a set. The last `keep` sets are kept (Go may still be importing the previous one).
"""

from __future__ import annotations

import json
import os
import shutil
from collections.abc import Iterable, Iterator
from pathlib import Path
from typing import Any, Protocol

from .contracts import VERSION_RE, Manifest


class ResultStore(Protocol):
    def save(self, manifest: Manifest, lines: Iterable[str]) -> None: ...
    def latest(self) -> dict[str, Any] | None: ...
    def records(self, version: str) -> Iterator[str] | None: ...
    def ping(self) -> bool: ...


def _manifest_json(m: Manifest) -> dict[str, Any]:
    out: dict[str, Any] = json.loads(m.model_dump_json(by_alias=True))
    return out


class FileResultStore:
    def __init__(self, root: str | Path, keep: int = 7) -> None:
        self.root = Path(root) / "results"
        self.root.mkdir(parents=True, exist_ok=True)
        self.keep = keep

    def save(self, manifest: Manifest, lines: Iterable[str]) -> None:
        final = self.root / manifest.version
        if final.exists():
            raise FileExistsError(f"result set {manifest.version} already exists")
        tmp = self.root / f".tmp-{manifest.version}"
        shutil.rmtree(tmp, ignore_errors=True)
        tmp.mkdir()
        with (tmp / "records.ndjson").open("w") as f:
            for line in lines:
                f.write(line + "\n")
        (tmp / "manifest.json").write_text(json.dumps(_manifest_json(manifest)))
        tmp.rename(final)
        pointer = self.root / ".LATEST.tmp"
        pointer.write_text(manifest.version)
        os.replace(pointer, self.root / "LATEST")
        self._prune()

    def _sets(self) -> list[Path]:
        return sorted(
            (p for p in self.root.iterdir() if p.is_dir() and not p.name.startswith(".")),
            key=lambda p: p.stat().st_mtime,
        )

    def _prune(self) -> None:
        for old in self._sets()[: -self.keep]:
            shutil.rmtree(old, ignore_errors=True)

    def latest(self) -> dict[str, Any] | None:
        pointer = self.root / "LATEST"
        if not pointer.exists():
            return None
        path = self.root / pointer.read_text().strip() / "manifest.json"
        return dict(json.loads(path.read_text())) if path.exists() else None

    def records(self, version: str) -> Iterator[str] | None:
        if not VERSION_RE.match(version) or version.startswith("."):
            return None
        path = self.root / version / "records.ndjson"
        if not path.exists():
            return None

        def gen() -> Iterator[str]:
            with path.open() as f:
                for line in f:
                    yield line.rstrip("\n")

        return gen()

    def ping(self) -> bool:
        return self.root.is_dir()


SCHEMA = """
create table if not exists result_sets (
  version    text primary key,
  manifest   jsonb not null,
  published  boolean not null default false,
  created_at timestamptz not null default now()
);
create table if not exists result_records (
  version text not null references result_sets (version) on delete cascade,
  line_no integer not null,
  body    text not null,
  primary key (version, line_no)
);
"""


class PgResultStore:
    """Uses psycopg against RECS_DATABASE_URL (recs-postgres only; never Go's database)."""

    def __init__(self, url: str, keep: int = 7) -> None:
        import psycopg

        self._psycopg = psycopg
        self.url = url
        self.keep = keep
        with self._conn() as c:
            c.execute(SCHEMA)

    def _conn(self) -> Any:
        return self._psycopg.connect(self.url, connect_timeout=5, autocommit=False)

    def save(self, manifest: Manifest, lines: Iterable[str]) -> None:
        with self._conn() as c, c.transaction():
            c.execute(
                "insert into result_sets (version, manifest) values (%s, %s)",
                (manifest.version, json.dumps(_manifest_json(manifest))),
            )
            with c.cursor().copy("copy result_records (version, line_no, body) from stdin") as cp:
                for n, line in enumerate(lines):
                    cp.write_row((manifest.version, n, line))
            c.execute(
                "update result_sets set published = true where version = %s", (manifest.version,)
            )
            c.execute(
                """delete from result_sets where version not in (
                     select version from result_sets order by created_at desc limit %s)""",
                (self.keep,),
            )

    def latest(self) -> dict[str, Any] | None:
        with self._conn() as c:
            row = c.execute(
                "select manifest from result_sets where published order by created_at desc limit 1"
            ).fetchone()
        return dict(row[0]) if row else None

    def records(self, version: str) -> Iterator[str] | None:
        if not VERSION_RE.match(version):
            return None
        with self._conn() as c:
            found = c.execute(
                "select 1 from result_sets where version = %s and published", (version,)
            ).fetchone()
        if not found:
            return None

        def gen() -> Iterator[str]:
            with self._conn() as c, c.cursor(name="records") as cur:
                cur.itersize = 5000
                cur.execute(
                    "select body from result_records where version = %s order by line_no",
                    (version,),
                )
                for (body,) in cur:
                    yield body

        return gen()

    def ping(self) -> bool:
        try:
            with self._conn() as c:
                c.execute("select 1")
            return True
        except (self._psycopg.Error, OSError):
            return False


def open_store(database_url: str, artifact_dir: str, keep: int) -> ResultStore:
    if database_url:
        return PgResultStore(database_url, keep)
    return FileResultStore(artifact_dir, keep)
