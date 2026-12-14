#!/usr/bin/env bash
# Smoke test for the Scaena twin image: builds twin/compose.yaml (the twin
# plus grafana/otel-lgtm), then checks the app, its logs, its telemetry in
# Loki and Prometheus, and the student shell's limits. Stops at the first
# failure. Leaves the stack running for a look; `docker compose -f
# twin/compose.yaml down -v` removes it.
set -euo pipefail
cd "$(dirname "$0")/.."
compose=(docker compose -f twin/compose.yaml)

# retry runs a check every 3 s for up to 90 s.
retry() {
  local what=$1; shift
  for _ in $(seq 1 30); do
    if "$@" >/dev/null 2>&1; then echo "ok   $what"; return 0; fi
    sleep 3
  done
  echo "FAIL $what"; exit 1
}

"${compose[@]}" up -d --build

retry "app is ready" curl -fsS localhost:8080/readyz
retry "responses carry X-Request-ID" sh -c 'curl -sI localhost:8080/verify | grep -qi "^x-request-id:"'
retry "app.log lines have request_id, trace_id and route" sh -c \
  "${compose[*]} exec -T twin tail -n 200 /var/log/laurelposts/app.log | jq -e -s 'map(select(.msg==\"http\" and .request_id and .trace_id and .route)) | length > 0'"
retry "Loki has the app's request lines" sh -c \
  "curl -fsG localhost:3100/loki/api/v1/query_range --data-urlencode 'query={service_name=\"laurelposts\"} | json | msg=\"http\"' --data-urlencode limit=1 | jq -e '.data.result | length > 0'"
retry "Prometheus has http_server_request_duration_seconds_count by route" sh -c \
  "curl -fsG localhost:9090/api/v1/query --data-urlencode 'query=http_server_request_duration_seconds_count{http_route=\"/c/{id}\"}' | jq -e '.data.result | length > 0'"
retry "Prometheus has go_goroutines" sh -c \
  "curl -fsG localhost:9090/api/v1/query --data-urlencode 'query=go_goroutines' | jq -e '.data.result | length > 0'"
if "${compose[@]}" exec -T -u student twin cat /run/twin/admin-token >/dev/null 2>&1; then
  echo "FAIL student can read the admin token"; exit 1
fi
echo "ok   student can't read the admin token"
if "${compose[@]}" exec -T -u student twin curl -fsS -X PUT -d '{"name":"off"}' 127.0.0.1:9091/profile >/dev/null 2>&1; then
  echo "FAIL student can switch the traffic profile"; exit 1
fi
echo "ok   student can't switch the traffic profile"
retry "student can query the database" "${compose[@]}" exec -T -u student twin \
  sqlite3 -readonly /data/certs.db 'select count(*) from certificates'
retry "student shell has sqlite3 curl ps less jq" "${compose[@]}" exec -T -u student twin sh -c 'command -v sqlite3 curl ps less jq'

# A staging twin: same image, different settings (design 5.11). The stage
# token is written the way Scaena writes it: through exec's standard input.
staging=twin-smoke-staging
docker rm -f "$staging" >/dev/null 2>&1 || true
"${compose[@]}" run -d --name "$staging" -e SCAENA_ENVIRONMENT=staging -e TRAFFIC_PROFILE=light twin >/dev/null
trap 'docker rm -f "$staging" >/dev/null 2>&1 || true' EXIT
retry "stage token written" sh -c "printf smoke-stage-token | docker exec -i -u app $staging sh -c 'umask 077; cat > /run/twin/stage-token'"
retry "Loki has staging logs" sh -c \
  "curl -fsG localhost:3100/loki/api/v1/query_range --data-urlencode 'query={service_name=\"laurelposts\", deployment_environment_name=\"staging\"}' --data-urlencode limit=1 | jq -e '.data.result | length > 0'"
if docker exec -u student "$staging" cat /run/twin/stage-token >/dev/null 2>&1; then
  echo "FAIL student can read the stage token"; exit 1
fi
echo "ok   student can't read the stage token"
# Capture first: with pipefail, grep -q's early exit would fail the pipe.
envs=$(docker exec -u student "$staging" sh -c 'cat /proc/[0-9]*/environ 2>/dev/null' | tr '\0' '\n' || true)
if grep -q smoke-stage-token <<<"$envs"; then
  echo "FAIL student can read the stage token from a process environment"; exit 1
fi
echo "ok   student can't read the stage token from any process environment"
if out=$("${compose[@]}" run --rm -e SCAENA_ENVIRONMENT=qa twin 2>&1); then
  echo "FAIL SCAENA_ENVIRONMENT=qa started"; exit 1
fi
echo "$out" | grep -q "must be production or staging" || { echo "FAIL qa: $out"; exit 1; }
echo "ok   an unknown environment is refused"
echo "all checks passed"
