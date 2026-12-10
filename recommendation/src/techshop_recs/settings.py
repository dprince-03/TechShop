"""Typed settings from the environment.

recs_database_url is the recommender's OWN database (recs-postgres) only; never Go's DATABASE_URL.
"""

from __future__ import annotations

import re

from pydantic import model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict

MIN_SECRET = 32
_WEAK = re.compile(r"change|example|replace|placeholder|secret", re.IGNORECASE)


def _weak(value: str) -> bool:
    return len(value) < MIN_SECRET or bool(_WEAK.search(value))


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    app_env: str = "development"
    # Go's internal listener, e.g. http://api:8081/internal (never routed by nginx).
    techshop_internal_url: str = "http://127.0.0.1:8081/internal"
    recs_client_id: str = "recommender"
    recs_client_secret: str = ""
    # Bearer token Go sends when it pulls results or asks for live scores (Go's RECS_API_TOKEN).
    recs_api_token: str = ""
    # Empty: results are kept as files under artifact_dir (development and tests).
    recs_database_url: str = ""
    artifact_dir: str = "./artifacts"
    keep_runs: int = 7
    # Days of history to train on (Go caps an export window at 400 days).
    history_days: int = 180

    @property
    def development(self) -> bool:
        return self.app_env == "development"

    @model_validator(mode="after")
    def _strong_secrets(self) -> Settings:
        """Outside development, refuse to start with missing, short or example secrets."""
        if self.development:
            return self
        for name in ("recs_client_secret", "recs_api_token"):
            if _weak(getattr(self, name)):
                raise ValueError(f"{name.upper()} must be at least {MIN_SECRET} random characters")
        if not self.recs_database_url:
            raise ValueError("RECS_DATABASE_URL is required outside development")
        return self
