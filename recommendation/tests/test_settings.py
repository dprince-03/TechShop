"""Settings refuse weak secrets outside development."""

from __future__ import annotations

import pytest
from pydantic import ValidationError

from techshop_recs.settings import Settings

STRONG = "Zq8" * 15


def test_development_needs_no_secrets() -> None:
    assert Settings(app_env="development").development


@pytest.mark.parametrize(
    "overrides",
    [
        {"recs_client_secret": "short"},
        {"recs_api_token": "change-me-to-a-long-random-secret-value-xx"},
        {"recs_database_url": ""},
    ],
)
def test_production_refuses_weak_settings(overrides: dict[str, str]) -> None:
    good = {
        "recs_client_secret": STRONG,
        "recs_api_token": STRONG,
        "recs_database_url": "postgres://recs@recs-postgres/recs",
    }
    with pytest.raises(ValidationError):
        Settings(app_env="production", **(good | overrides))
    Settings(app_env="production", **good)
