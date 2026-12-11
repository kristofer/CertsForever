# Scaena twin of laurelposts.com: the app, seed data, a fake email provider
# (Mailpit), synthetic traffic and an OpenTelemetry Collector in one
# container. Build from the repository root:
#
#   docker build -f twin/Dockerfile -t laurelposts-twin .
#
# See twin/README.md.
ARG GO_IMAGE=golang:1.27-bookworm
ARG MAILPIT_IMAGE=axllent/mailpit:v1.35.0
ARG OTELCOL_IMAGE=otel/opentelemetry-collector-contrib:0.167.0

FROM ${MAILPIT_IMAGE} AS mailpit
FROM ${OTELCOL_IMAGE} AS otelcol

# ---- build -----------------------------------------------------------------
FROM ${GO_IMAGE} AS build
ARG VERSION=dev
ARG COMMIT=
ENV CGO_ENABLED=1 GOFLAGS=-mod=readonly
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath \
      -ldflags="-s -w -X certsforever/internal/buildinfo.Version=${VERSION} -X certsforever/internal/buildinfo.Commit=${COMMIT}" \
      -o /out/ ./cmd/certsforever ./cmd/twinseed ./cmd/twintraffic
RUN mkdir -p /seed && /out/twinseed -db /seed/certs.db -ids /seed/ids.txt

# ---- runtime ---------------------------------------------------------------
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends tini sqlite3 curl procps less jq ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 1000 --create-home --shell /bin/bash app \
 && useradd --uid 1001 --create-home --shell /bin/bash student \
 && install -d -o app -g app -m 0755 /data /var/log/laurelposts \
 && install -d -o app -g app -m 0700 /run/twin
COPY --from=mailpit /mailpit /usr/local/bin/mailpit
COPY --from=otelcol /otelcol-contrib /usr/local/bin/otelcol-contrib
COPY --from=build /out/certsforever /out/twintraffic /usr/local/bin/
COPY --from=build --chown=app:app /seed /seed
COPY twin/otelcol.yaml /etc/twin/otelcol.yaml
COPY twin/entrypoint.sh /usr/local/bin/twin-entrypoint

ENV CERTS_ENV=development \
    CERTS_ADDR=:8080 \
    CERTS_DB=/data/certs.db \
    CERTS_BASE_URL=http://localhost:8080 \
    CERTS_SMTP_URL=smtp://127.0.0.1:1025 \
    CERTS_MAIL_FROM=noreply@laurelposts.test \
    CERTS_ADMIN_TOKEN_FILE=/run/twin/admin-token \
    OTEL_SERVICE_NAME=laurelposts \
    OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 \
    OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=production \
    TRAFFIC_PROFILE=baseline
USER app
WORKDIR /data
EXPOSE 8080 8025
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/readyz || exit 1
ENTRYPOINT ["tini", "--", "/usr/local/bin/twin-entrypoint"]
