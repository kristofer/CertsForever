# laurelposts twin

A Scaena training copy ("twin") of this app: one container with the app,
seed data, a fake email provider, synthetic traffic and an OpenTelemetry
Collector. Scaena runs one per team on the course server; students can also
run one on their own machine for practice.

| Process | What it is | Port |
| --- | --- | --- |
| `certsforever serve` | The app, as laurelposts.com, logging JSON to stdout and `/var/log/laurelposts/app.log` | 8080 |
| `mailpit` | Fake email provider: catches every email the app sends | 8025 (web UI), 1025 (SMTP, local only) |
| `twintraffic` | Synthetic users; control port takes `PUT /profile {"name": "off" \| "light" \| "baseline" \| "graduation"}` with `Authorization: Bearer <contents of /run/twin/control-token>` | 9091 (local only) |
| `otelcol-contrib` | Sends traces, metrics and the log file to the course collector, tagged with the team | 4318 (local only) |

## Running it

```bash
docker compose -f twin/compose.yaml up -d --build   # the twin plus grafana/otel-lgtm
scripts/twin-smoke.sh                               # build and check everything
docker compose -f twin/compose.yaml down -v         # remove it
```

Grafana is on http://localhost:3000 and Mailpit on http://localhost:8025.

Settings: `SCAENA_TEAM` (required) names the team; `SCAENA_OTLP_ENDPOINT`
(required) is the course collector; `SCAENA_ENVIRONMENT` (`production`, the
default, or `staging`) becomes `deployment.environment.name` on all
telemetry, so one image serves both environments; `TRAFFIC_PROFILE` (default
`baseline`; `light` for staging) is the starting traffic.

## Stage agent

Scaena builds its own image on top of this one that adds
`/usr/local/bin/stageagent`; the entrypoint starts it when it is there. Its
token is never a container setting, because every `exec` shell (the
student's included) inherits those: Scaena writes it to
`/run/twin/stage-token` (mode 0600, user `app`) through `exec`'s standard
input after the twin starts.

## Users

- `app` runs every process and owns the data, the log file and two tokens
  regenerated at each start: `/run/twin/admin-token` (the app's admin API)
  and `/run/twin/control-token` (the traffic control port). Scaena's stage
  agent runs as `app` to read them.
- `student` (uid 1001) is the shell user: it can read the log and run
  `sqlite3`, `curl`, `ps`, `less` and `jq`, but can't read either token, so
  it can't change the traffic or call the admin API.
- Known gap: the student shell can reach the Collector's OTLP port
  (127.0.0.1:4318) and send made-up telemetry, tagged with its own team.
  Accepted for now; the course collector is where to filter it if needed.

## Seed data and traffic

The image is built with 40 programs (`prog01`…`prog40`, ID prefixes `PAA`…),
300 courses and 60,000 synthetic certificates (`cmd/twinseed`, about 5 s).
A twin keeps its data when the image is rebuilt, and certificate IDs are
random, so the entrypoint rewrites `/seed/ids.txt`, the list the traffic
asks for, from `/data/certs.db` at every start. To check that against a built
image: `go test -tags docker -run TestTrafficAsks ./internal/twin/`.
The `graduation` profile imports a 4,000-row cohort into `prog01` with email
on, then has graduates click their claim links (`cmd/twintraffic`). The
`baseline` profile imports a 200-row cohort when it starts, then has a
graduate open their claim page and make the certificate public about every
5 seconds.

## Measured (Dec 11, 2026, Apple silicon, Docker Desktop)

- Image size: 793MB, most of it the Collector (`otelcol-contrib`).
- Memory with baseline traffic: about 161.3MiB for the twin. The local
  `grafana/otel-lgtm` stack uses about 670 MiB more; on the course server
  that stack is shared by every team.
