#!/usr/bin/env bash
# Starts every process of the twin as user app: Mailpit, the Collector, the
# app (its JSON log teed to /var/log/laurelposts/app.log for the Collector
# and for students' shells) and the traffic generator. The container exits
# when any of them does.
set -euo pipefail
: "${SCAENA_TEAM:?SCAENA_TEAM must name the team this twin belongs to}"
: "${SCAENA_OTLP_ENDPOINT:?SCAENA_OTLP_ENDPOINT must point at the course collector}"
export SCAENA_ENVIRONMENT="${SCAENA_ENVIRONMENT:-production}"
case "$SCAENA_ENVIRONMENT" in
  production|staging) ;;
  *) echo "SCAENA_ENVIRONMENT must be production or staging, not ${SCAENA_ENVIRONMENT}" >&2; exit 2 ;;
esac
export OTEL_RESOURCE_ATTRIBUTES="deployment.environment.name=${SCAENA_ENVIRONMENT}"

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
# The traffic asks for the certificates in this twin's own data, which it
# may have kept from an earlier image: IDs are random, so the list built
# into this image can name certificates the twin has never had.
sqlite3 -readonly /data/certs.db \
  "SELECT id FROM certificates WHERE visibility = 'public'" > /seed/ids.txt
# localhost is the platform host (CERTS_BASE_URL), so synthetic requests take
# the same path through the app as real ones (no custom-domain lookup).
twintraffic -base http://localhost:8080 -ids /seed/ids.txt \
  -admin-token-file /run/twin/admin-token -control-token-file /run/twin/control-token \
  -profile "${TRAFFIC_PROFILE}" &
# Scaena adds the stage agent to its own build of this image. Its token is
# never a container setting (every `exec` shell, the student's included,
# inherits those): Scaena writes it to /run/twin/stage-token through exec's
# standard input after starting the twin, and the agent waits for the file.
if [ -x /usr/local/bin/stageagent ]; then
  stageagent -token-file /run/twin/stage-token &
fi

wait -n
exit $?
