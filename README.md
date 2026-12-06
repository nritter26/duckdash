# Duck Dash

Duck Dash is a Go + HTMX dashboard for the Mallard cluster. It renders a 70-panel Prometheus overview over WebSocket, subscribes to ntfy alerts, keeps a short notification history, exposes an SSE notification feed and custom notification API, and can turn critical alerts into Piper-generated WAV speech for an iPhone/Safari browser.

## Pipeline

```text
ntfy topics
    │  JSON stream + 24h history poll
    ▼
Go notification manager
    ├── NotificationStore (last 100, dedupe by ID)
    ├── SSE /events ──────────────▶ dashboard notification feed
    ├── GET /api/notifications ───▶ history JSON
    ├── POST /api/notify ─────────▶ custom notifications
    └── SpeechWorker
           ├── critical firing alert ──▶ Piper ──▶ WAV in AUDIO_DIR
           ├── resolved alert ─────────▶ generated chime
           └── burst ──────────────────▶ "N alerts firing."
                                              │
                                              ▼
                                   GET /audio/<name> ──▶ browser <audio>
```

## Features

- **Prometheus dashboard:** 70 panels in 7 sections: fleet, GPU, CPU, Android edge worker, memory and network, Kubernetes workloads, and the MPC i7 host. Supports stat, bar gauge, gauge, time-series, and table panels with thresholds, mappings, overrides, stacked charts, units, SVG charts, and merged fleet tables.
- **Filters:** node and namespace selectors are applied to PromQL through `$node` and `$namespace`; filter state is kept in the URL.
- **Live updates:** WebSocket `/ws` pushes a fresh dashboard fragment every `-interval` (default 5s). HTMX/`/fragment` is the fallback and powers manual `SYNC`. `ALL` expands or folds sections.
- **Cyberpunk HUD UI:** responsive, mobile-friendly styling on a `#0D0B1A` base with cyan and purple accents, animated link status, and angled panel details.
- **ntfy ingestion:** subscribes to comma-separated topic URLs, loads a configurable history window (default 24h), reconnects with exponential backoff, and deduplicates messages.
- **Notification feed:** SSE `/events` sends a snapshot plus `notification` and `audio` events; `/api/notifications` returns the latest 100.
- **Custom notifications:** `POST /api/notify` accepts JSON or plain text, with optional bearer-token protection.
- **Piper TTS:** generates speech once per critical firing alert or burst, stores WAV files in `AUDIO_DIR`, and serves them from `/audio/`. Piper failure never blocks notification delivery.
- **Resolved chime:** resolved alerts point at a generated `/audio/chime.wav` instead of speech when audio is available.
- **Burst collapse:** critical alerts arriving inside `-speech-window` (default 4s) are spoken as one summary, e.g. "Five alerts firing."
- **Silent history:** ntfy history is stored and streamed but never chimes or speaks.
- **Mobile audio unlock:** the browser UI uses one reused `<audio>` element and an `ENABLE AUDIO` button that plays a silent clip once to satisfy iOS Safari's user-gesture requirement.

## Requirements

- **Go 1.22** (from `go.mod`; standard library only).
- **Prometheus** reachable at the configured base URL. Most panels assume kube-state-metrics, node-exporter, NVIDIA SMI metrics, and the Mallard Android exporter.
- **ntfy** server and topic URL(s), for example `http://192.168.1.121:8091/mallard-alerts`.
- **Optional Piper** binary and voice model for speech. If either is missing, the server still runs and notifications remain silent.
  - Expected local paths: `tools/piper/piper` and `tools/piper/voices/en_US-lessac-medium.onnx` (the `.onnx.json` voice config should sit next to it).
  - Piper binaries, shared libraries, and voice models are local installs and may not be committed. The binary's shared libraries live alongside it; the service adds the binary directory to `LD_LIBRARY_PATH`.
- A writable audio directory. The default is `$TMPDIR/duckdash-audio`; the chime is generated there at startup when possible.
- Node.js is optional, only for `node --check static/app.js`.

## Quick start

```bash
# Run with defaults
go run .

# Or build a binary
go build -o duck-dash .
./duck-dash
```

Open <http://localhost:8080>. Override `-prometheus` and `-ntfy` if your services are not at the defaults. On iPhone, tap **ENABLE AUDIO** once before relying on speech; Safari requires a user gesture.

## Docker / Portainer

The repo ships a multi-stage `Dockerfile` and `docker-compose.yml`. The image builds Duck Dash and bundles Piper 1.2.0 with the `en_US-lessac-medium` voice, so speech works without host installs. `.env` is copied into the image at `/app/.env`; compose also loads it with `env_file` and overrides `AUDIO_DIR`, `PIPER_BIN`, and `PIPER_VOICE` for the container layout.

Deploy it as a Portainer stack from this Git repository with compose path `docker-compose.yml`. The dashboard listens on `:7877` inside the container and is published on `${DUCK_PORT:-7877}`; generated WAVs live in the `duckdash-audio` volume.

```bash
docker compose up -d --build
```

## Configuration

Flags override environment variables. Environment fallbacks are only used when non-empty. Duration values use Go syntax, e.g. `5s`, `6h`, `5m`.

A local `.env` file is loaded at startup; copy `.env.example` to `.env` and edit it. Variables already exported in the shell take precedence, and flags still win over both.

| Flag | Environment | Default | Description |
|---|---|---|---|
| `-listen` | `DUCK_LISTEN` | `:8080` | HTTP listen address |
| `-prometheus` | `PROMETHEUS_URL` | `http://192.168.1.121:9090` | Prometheus base URL |
| `-interval` | — | `5s` | Dashboard refresh interval: cache TTL, WebSocket push rate, and WS read deadline basis |
| `-window` | — | `6h` | Time window for range charts |
| `-step` | — | `5m` | Prometheus range query resolution |
| `-ntfy` | `NTFY_TOPICS` | `http://192.168.1.121:8091/mallard-alerts` | Comma-separated ntfy topic base URLs; `/json` is appended |
| `-ntfy-since` | `NTFY_SINCE` | `24h` | Initial ntfy history window |
| `-piper` | `PIPER_BIN` | `tools/piper/piper` | Path to the Piper executable |
| `-voice` | `PIPER_VOICE` | `tools/piper/voices/en_US-lessac-medium.onnx` | Path to the Piper voice model |
| `-audio-dir` | `AUDIO_DIR` | `$TMPDIR/duckdash-audio` | Directory for generated WAV files |
| `-speech-window` | — | `4s` | Burst aggregation window before speaking |
| `-notify-token` | `NOTIFY_TOKEN` | empty | Optional token required by `POST /api/notify` |

## HTTP endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/` | GET | Dashboard page; accepts `node` and `namespace` filters |
| `/fragment` | GET | Dashboard HTML fragment for HTMX; `force=1` bypasses the cache |
| `/ws` | GET (WebSocket) | Live full-fragment dashboard stream; uses the same filters |
| `/events` | GET (SSE) | Initial `snapshot` of the latest 100 notifications, then `notification` and `audio` events; 15s heartbeat |
| `/api/notifications` | GET | Latest 100 notifications as JSON |
| `/api/notify` | POST | Create a custom notification; JSON or plain text |
| `/audio/<name>` | GET | Serve generated WAV files and `chime.wav`; 404 when audio is unavailable |
| `/healthz` | GET | Query Prometheus `up`; returns JSON (`series`, `notifications`) and 503 when Prometheus is unreachable |

Static assets are served from `/static/`. `/favicon.ico` redirects to `/static/favicon-32.png`.

## Custom notifications

JSON fields are `title`, `message`, `category`, and `priority` (1–5). Known categories are `system`, `monitoring`, `mallard`, and `custom`; unknown categories are normalized to `custom`. Title defaults to `Notification`, category to `custom`, and priority to `3`. An optional `id` can be supplied for idempotency. A duplicate ID returns HTTP 200 with `{"duplicate":true}`; a new notification returns HTTP 202 with the stored object.

```bash
curl -sS -X POST http://localhost:8080/api/notify \
  -H 'Content-Type: application/json' \
  -d '{
    "title": "[FIRING] TargetDown",
    "message": "mallard-android-01 is down",
    "category": "monitoring",
    "priority": 5
  }'
```

Plain-text body becomes the message; title/category/priority can come from query parameters:

```bash
curl -sS -X POST 'http://localhost:8080/api/notify?title=Backup&category=system&priority=4' \
  -H 'Content-Type: text/plain' \
  --data 'Nightly backup finished'
```

With `-notify-token` or `NOTIFY_TOKEN`, send the token as `Authorization: Bearer ...`:

```bash
curl -sS -X POST http://localhost:8080/api/notify \
  -H "Authorization: Bearer $NOTIFY_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"[FIRING] DiskFull","message":"Disk 91 percent full","category":"system","priority":5}'
```

`X-Notify-Token: $NOTIFY_TOKEN` and `?token=$NOTIFY_TOKEN` are also accepted. Prefer the header forms; query tokens can leak into logs and history. Request bodies are limited to 64 KiB.

## Audio behavior

- **Critical firing only:** speech is generated only for non-historical notifications that are not resolved and have `priority >= 4`. Resolved alerts point at the chime when audio is available; history stays silent.
- **One reused audio element:** the intended browser UI plays every WAV through a single `<audio id="alert-audio">` element.
- **Unlock gesture:** `ENABLE AUDIO` plays a short silent clip once so iOS Safari permits later playback without another tap.
- **Generated once:** the SpeechWorker generates a WAV once per notification or burst, saves it under `AUDIO_DIR`, updates `audio_url` in the store, and broadcasts an SSE `audio` event. Files older than 2 hours are removed by an hourly cleanup.
- **Speech cleanup:** brackets, markdown, URLs, HTML, emoji, and symbols are stripped; `%`, durations, `xN`, and camelCase are expanded. Speech is capped at 600 characters.
- **Bursts:** if multiple critical alerts arrive within `-speech-window`, the spoken text is a summary such as "Five alerts firing." rather than reading each alert.
- **Failure isolation:** a missing Piper binary, missing voice, timeout, or generation error is logged; the notification is still stored and streamed.

## ntfy behavior

- Each comma-separated topic URL gets a subscriber. The code normalizes the URL to `.../json`.
- On startup it polls history with `poll=1&since=<ntfy-since>`, processes up to 100 `message` events per topic, and marks them historical (silent).
- It then opens a live JSON stream from the last seen timestamp. Only `event: "message"` entries are ingested; keepalives and other events are ignored.
- Reconnects use exponential backoff from 1s, doubling to a 1m cap. A connection that stayed up for more than 10s resets the backoff.
- Deduplication uses the ntfy `id`; if missing, a SHA-1 hash of topic/title/message/time is used. The store keeps the newest 100 notifications and drops duplicates before broadcast and TTS.
- Categories are inferred from the topic, title, and tags: `mallard`, `system`, `monitoring` (alert/monitor/prometheus topics, firing/resolved titles, or warning tags), otherwise `custom`.

## Testing

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
node --check static/app.js   # if Node is available
```

`go test ./...`, `go vet ./...`, `go build ./...`, and `node --check static/app.js` pass in this checkout. `go test -race ./...` is recommended before deploying.

## Security notes

Duck Dash is designed as a LAN service. It does not provide TLS or authentication for the dashboard, WebSocket, SSE feed, notification history, or audio files. The optional `NOTIFY_TOKEN` protects only `POST /api/notify`. Use a firewall, VPN, or authenticated reverse proxy before exposing it to an untrusted network.

Do not commit `NOTIFY_TOKEN`, Piper binaries, shared libraries, or voice models. Prefer `Authorization` or `X-Notify-Token` over `?token=` to avoid leaking the token through logs. WebSocket upgrades check same-host `Origin`; audio paths are sanitized against traversal. There is no rate limiting.
