"""Command line: techshop-recs run-nightly | evaluate | serve | sample."""

from __future__ import annotations

import json
import logging
from datetime import UTC, datetime
from pathlib import Path

import typer

from .io.api import ExportClient
from .io.store import open_store
from .settings import Settings

app = typer.Typer(help="TechShop recommendations", no_args_is_help=True)


def _setup() -> Settings:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
    return Settings()


@app.command("run-nightly")
def run_nightly(
    ignore_gates: bool = typer.Option(False, help="Development only: switch every model on."),
) -> None:
    """Export from Go, train the gated models, evaluate, and store the result set for Go to pull."""
    from .pipelines.nightly import run

    s = _setup()
    if ignore_gates and not s.development:
        raise typer.BadParameter("--ignore-gates is only allowed when APP_ENV=development")
    store = open_store(s.recs_database_url, s.artifact_dir, s.keep_runs)
    with ExportClient(s.techshop_internal_url, s.recs_client_id, s.recs_client_secret) as client:
        result = run(client, store, Path(s.artifact_dir), s.history_days, s.keep_runs, ignore_gates)
    typer.echo(result.report)


@app.command()
def evaluate() -> None:
    """Print the newest stored run's manifest (models on/off, metrics, row counts)."""
    s = _setup()
    manifest = open_store(s.recs_database_url, s.artifact_dir, s.keep_runs).latest()
    typer.echo(json.dumps(manifest, indent=2) if manifest else "no result set yet")


@app.command()
def serve(host: str = "0.0.0.0", port: int = 8090) -> None:
    """Run the API Go pulls results from (and the optional live scoring)."""
    import uvicorn

    from .serving.app import create_app

    s = _setup()
    store = open_store(s.recs_database_url, s.artifact_dir, s.keep_runs)
    uvicorn.run(
        create_app(store, s.artifact_dir, s.recs_api_token), host=host, port=port, log_level="info"
    )


@app.command()
def sample(out: Path = Path("artifacts/sample"), seed: int = 7) -> None:
    """Write a synthetic catalogue and interactions (NDJSON) for trying the pipeline offline."""
    from .sample import write_sample

    write_sample(out, seed, datetime.now(UTC))
    typer.echo(f"wrote {out}/catalogue.ndjson and {out}/interactions.ndjson")


if __name__ == "__main__":
    app()
