# laurelposts twin

A Scaena training copy ("twin") of this app: one container with the app,
seed data, a fake email provider, synthetic traffic and an OpenTelemetry
Collector. Scaena runs one per team on the course server; students can also
run one on their own machine for practice.

| Process | What it is | Port |
| --- | --- | --- |
| `certsforever serve` | The app, as laurelposts.com, logging JSON to stdout and `/var/log/laurelposts/app.log` | 8080 |
| `mailpit` | Fake email provider: catches every email the app sends | 8025 (web UI), 1025 (SMTP, local only) |
| `twintraffic` | Synthetic users; control port takes `PUT /profile {"name": "off" \| "baseline" \| "graduation"}` | 9091 (local only) |
| `otelcol-contrib` | Sends traces, metrics and the log file to the course collector, tagged with the team | 4318 (local only) |

## Running it

```bash
docker compose -f twin/compose.yaml up -d --build   # the twin plus grafana/otel-lgtm
scripts/twin-smoke.sh                               # build and check everything
docker compose -f twin/compose.yaml down -v         # remove it
```

Grafana is on http://localhost:3000 and Mailpit on http://localhost:8025.

Settings: `SCAENA_TEAM` (required) names the team; `SCAENA_OTLP_ENDPOINT`
(required) is the course collector; `TRAFFIC_PROFILE` (default `baseline`)
is the starting traffic.

## Users

- `app` runs every process and owns the data, the admin token
  (`/run/twin/admin-token`, regenerated at each start) and the log file.
- `student` (uid 1001) is the shell user: it can read the log and run
  `sqlite3`, `curl`, `ps`, `less` and `jq`, but can't read the admin token.

## Seed data and traffic

The image is built with 40 programs (`prog01`…`prog40`, ID prefixes `PAA`…),
300 courses and 60,000 synthetic certificates (`cmd/twinseed`, about 5 s).
The `graduation` profile imports a 4,000-row cohort into `prog01` with email
on, then has graduates click their claim links (`cmd/twintraffic`).

## Measured (Dec 11, 2026, Apple silicon, Docker Desktop)

- Image size: 793MB, most of it the Collector (`otelcol-contrib`).
- Memory with baseline traffic: about 161.3MiB for the twin. The local
  `grafana/otel-lgtm` stack uses about 670 MiB more; on the course server
  that stack is shared by every team.
