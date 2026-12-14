#!/usr/bin/env bash
# Starts every process of the twin as user app: Mailpit, the Collector, the
# app (its JSON log teed to /var/log/laurelposts/app.log for the Collector
# and for students' shells) and the traffic generator. The container exits
# when any of them does.
set -euo pipefail
: "${SCAENA_TEAM:?SCAENA_TEAM must name the team this twin belongs to}"
: "${SCAENA_OTLP_ENDPOINT:?SCAENA_OTLP_ENDPOINT must point at the course collector}"

[ -f /data/certs.db ] || cp /seed/certs.db /data/certs.db
umask 077
head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > /run/twin/admin-token
head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > /run/twin/control-token
umask 022
touch /var/log/laurelposts/app.log

mailpit --smtp 127.0.0.1:1025 --listen 0.0.0.0:8025 --quiet &
otelcol-contrib --config /etc/twin/otelcol.yaml &
(certsforever serve 2>&1 | tee -a /var/log/laurelposts/app.log) &

for _ in $(seq 1 60); do
  curl -fsS http://127.0.0.1:8080/readyz >/dev/null 2>&1 && break
  sleep 1
done
# localhost is the platform host (CERTS_BASE_URL), so synthetic requests take
# the same path through the app as real ones (no custom-domain lookup).
twintraffic -base http://localhost:8080 -ids /seed/ids.txt \
  -admin-token-file /run/twin/admin-token -control-token-file /run/twin/control-token \
  -profile "${TRAFFIC_PROFILE}" &

wait -n
exit $?
