# TechShop recommendation system

Python service that trains product recommendations every night and serves them to the Go API.
The full design is in [`../docs/recommendations.md`](../docs/recommendations.md).

## Rules
- **Owns its own database, never Go's.** Python keeps its result sets in a private Postgres
  (`recs-postgres`, Docker network only). It reads pseudonymised exports from the Go API's internal
  endpoints, and a Go job pulls the finished results through this service's API into Go's tables.
  `tests/test_no_db_access.py` fails if it is ever pointed at Go's database.
- **Pseudonymised data only.** Exports carry HMAC subject and visit ids, never user ids, names,
  phones or emails; people without personalisation consent have no subject id at all.
- Every model is **gated**: it only ships once its data threshold is met and it beats its baseline
  offline (`configs/gates.yaml`). Each run's manifest says which models are on and why.
- The live service (`POST /v1/score`) is optional and off by default (feature flag
  `recs.live_service` in the API, timeout and circuit breaker; Go keeps its own order on failure).

## How a night works
1. `run-nightly` gets a 5-minute token (`POST /internal/auth/token`, scope `recs.export`) and streams
   `GET /internal/recs/export/catalogue` and `/interactions` (NDJSON; the run stops if the
   `{"end":true}` marker is missing).
2. It cleans the data (unknown products, repeats, crawler-like visits), splits it by time (the last
   7 days are the test window) and trains each generator whose data gate passes.
3. Each generator is compared with its baseline at k = 8 (NDCG, precision, recall, hit rate):
   global popularity for personal shelves, "same category, best rated" for item shelves. Only
   winners are refitted on all data. List quality (coverage, novelty, diversity, vendor share) is
   recorded too.
4. Records are checked against Go's import rules, stored as one result set, and model files for
   live scoring are written to `artifacts/runs/<version>/` (the last 7 runs are kept).
5. Go calls `GET /v1/results/latest` (204 until a set exists) and `GET /v1/results/{version}/records`
   with its bearer token, checks the rows again and switches to the new set in one transaction.

| Generator | Output | Ships when |
|---|---|---|
| G1 popularity | `popularity` 7d / 30d | always (last fallback) |
| G2 content (TF-IDF) | `item_neighbour` similar | day one (≥ 50 products) |
| G4 co-occurrence | `item_neighbour` bought together / also viewed | ≥ 2,000 orders / ≥ 20,000 visits |
| G5 ALS, G6 BPR | personal candidates | ≥ 5,000 consenting users |
| G7 item2vec | `item_vector`, similar | ≥ 20,000 visits |
| G8 two-tower | personal candidates | ≥ 50,000 users |
| G9 SASRec | live next-item scores | ≥ 100,000 visits |
| R1 blender | `subject_candidate` | when any personal generator ships |
| R2 LightGBM ranker | replaces R1 | labelled impressions exported (not yet) |

## Commands
```bash
make recs-install                      # .venv with CPU-only torch (Python 3.13+)
cp .env.example .env                   # fill in; never DATABASE_URL
.venv/bin/techshop-recs serve          # results API + live scoring on :8090
.venv/bin/techshop-recs run-nightly    # one training run (cron: once a night)
.venv/bin/techshop-recs evaluate       # newest run's manifest: models on/off, metrics, rows
.venv/bin/techshop-recs sample         # synthetic NDJSON for offline experiments
make recs-check                        # ruff, mypy (strict), pytest
```
`run-nightly --ignore-gates` switches every model on regardless of data; it is refused unless
`APP_ENV=development`. Set `RECS_TEST_DATABASE_URL` to also test the Postgres result store.

In Docker (`infra/docker/compose.recs.yml`): `recommender` serves; `recommender-batch` (profile
`batch`) is the nightly run. Go's `RECS_API_URL` (and `RECS_LIVE_URL`, if live scoring is used)
point at the `recommender` service; `RECS_API_TOKEN` is the same value on both sides.

## Layout
- `configs/`: gates, shelves and model hyper-parameters
- `src/techshop_recs/`: `io` (export client, contracts, result store), `data`, `features`,
  `models` (G1–G9, R1, R2), `gating`, `evaluation`, `pipelines/nightly.py`, `serving`, `sample.py`
- `tests/`: synthetic data with learnable structure (not real data), contract and API tests
- The Dockerfile is `infra/docker/recommendation.Dockerfile` (all Docker files live in `infra/docker/`)

## Known limits
- gensim 4 has no wheel for Python 3.14, so item2vec is skipped on 3.14; the image and CI use 3.13.
- Go does not export recommendation impressions yet, so R2 cannot train; R1 ranks.
- Category and state popularity are not exported to Go yet (Go accepts site-wide popularity only).
