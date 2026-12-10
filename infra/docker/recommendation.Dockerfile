# TechShop recommendation system (nightly batch + the API Go pulls results from). Build:
#   docker build -f infra/docker/recommendation.Dockerfile -t techshop-recs recommendation/
# One image, two commands: `run-nightly` (batch) and `serve` (results API + optional live scoring).
FROM python:3.13-slim

# libgomp1: OpenMP runtime LightGBM and implicit need; the slim image doesn't ship it.
RUN apt-get update \
 && apt-get install -y --no-install-recommends libgomp1 \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --uid 10001 recs

WORKDIR /app
COPY pyproject.toml README.md ./
COPY src ./src
COPY configs ./configs
# CPU-only torch (the default index serves CUDA builds of several GB); the serving extra adds
# FastAPI and uvicorn.
RUN pip install --no-cache-dir --extra-index-url https://download.pytorch.org/whl/cpu ".[serving]" \
 && mkdir -p /app/artifacts \
 && chown recs /app/artifacts

ENV RECS_CONFIG_DIR=/app/configs \
    ARTIFACT_DIR=/app/artifacts \
    OPENBLAS_NUM_THREADS=1 \
    PYTHONUNBUFFERED=1
USER recs
EXPOSE 8090
ENTRYPOINT ["techshop-recs"]
CMD ["serve"]
