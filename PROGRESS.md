# Duck Dash Progress / Handoff

Last updated: 2026-12-05 (Asia/Bangkok)
Repository: `/home/mallard/Documents/ai-room/duck-dash`
Base commit: `cc6e131` — `Add ntfy alerts, Piper TTS, SSE feed, and neon UI`

## Status

The main implementation is complete and the Go test suite is green. The remaining work is runtime/device verification and a few small polish items.

- Go tests: `go test -count=1 ./...` PASS
- Vet: `go vet ./...` PASS
- Build: `go build -o /tmp/duckdash-check .` PASS
- JS syntax: `node --check static/app.js` PASS
- Custom-notification end-to-end: PASS (SSE snapshot, notification, audio event, WAV served)
- Live ntfy publish/stream: not tested in this session
- iPhone/Safari playback: not tested on device
- `go test -race ./...`: not yet run after the final UI changes

## What Was Built

### Backend
- `notifications.go`: notification model, fixed categories (`system`, `monitoring`, `mallard`, `custom`), normalization, dedupe/history store (newest 100), event hub, and `Notifier` (silent history, resolved chime, critical speech enqueue).
- `ntfy.go`: ntfy JSON parsing, URL construction (`/json`, `poll=1&since=...`), topic/category inference, 24h history load, live stream, reconnect with exponential backoff, SHA-1 fallback IDs.
- `tts.go`: speech sanitization, burst summaries (`Five alerts firing.`), Piper engine (`LD_LIBRARY_PATH` support), disabled-engine fallback, WAV audio store, speech worker with burst debounce, generated chime, WAV writer.
- `sse.go`: `/events` SSE endpoint with `snapshot`, `notification`, and `audio` events plus 15s keepalives.
- `main.go`: flags/env wiring, Piper/chime/audio setup, ntfy subscribers, custom notification API, audio serving, 5s default interval, gzip middleware (skips `.wav`), graceful shutdown.
- Endpoints: `/events`, `/api/notifications`, `/api/notify`, `/audio/`; existing `/`, `/fragment`, `/ws`, `/healthz` retained.

### Frontend
- `templates/page.html`: alert feed, server-rendered notification list, one reused `<audio id="alert-audio">`, `ENABLE AUDIO` button, 5s refresh marker, SSE endpoint data.
- `templates/dash.html`: existing dashboard section/panel markup retained.
- `static/app.css`: neon cyberpunk rewrite using the required 10-color palette; mobile/Safari 12.1-friendly layout.
- `static/app.js`: existing WS/HTMX/filter/reconnect behavior retained; added SSE snapshot/notification/audio handling, one-element audio unlock/queue, 5s polling fallback, per-alert PLAY buttons, no `new Audio()`.
- `static/silence.wav`: 0.15s silent 22050 Hz mono PCM clip for iOS audio unlock.

### Docs / Assets
- `README.md`: project overview, pipeline, features, setup, flags/env, endpoints, curl examples, audio/ntfy behavior, testing, security notes.
- `panels.json`: 45 panels / 7 sections; colors remapped to the new palette.
- `fetch.go` palette updated; `panels.json` colors updated.
- `.gitignore`: excludes local `tools/piper/` runtime (112MB) and build artifacts.

## Verification Evidence

Commands run:

```bash
cd /home/mallard/Documents/ai-room/duck-dash
go test -count=1 ./...
go vet ./...
go build -o /tmp/duckdash-check .
node --check static/app.js
```

End-to-end critical-alert test:

```bash
/tmp/duckdash-check -listen 127.0.0.1:18081 -ntfy= \
  -audio-dir /tmp/duckdash-audio-test \
  -piper tools/piper/piper \
  -voice tools/piper/voices/en_US-lessac-medium.onnx \
  -speech-window 200ms

curl -N http://127.0.0.1:18081/events
curl -X POST http://127.0.0.1:18081/api/notify \
  -H 'Content-Type: application/json' \
  -d '{"title":"[FIRING] E2E Test","message":"Disk 91 percent full","category":"system","priority":5}'
```

Observed:
- `snapshot` with `[]`
- `notification` with the stored alert
- `audio` with `{"ids":["..."],"audio_url":"/audio/speech-....wav"}`
- WAV: RIFF PCM, 16-bit, mono, 22050 Hz, 3.84s
- `chime.wav` generated at startup

Note: an earlier attempt killed the server while Piper was still generating (after the 4s default burst window). That was a test-harness timing issue, not a Piper failure. Use `-speech-window 200ms` for quick manual tests.

## Remaining Work / Next Steps

1. Run `go test -race ./...`.
2. Live ntfy verification:
   - Start normally with `-ntfy http://192.168.1.121:8091/mallard-alerts` (or omit `-ntfy=` to use the default).
   - Confirm history appears silently, then publish a test ntfy message (or wait for a real alert).
   - Confirm SSE `notification` and Piper `audio` events arrive.
3. Resolved-alert runtime check:
   - POST a title containing `[RESOLVED]` and confirm `audio_url` is `/audio/chime.wav`.
4. Burst check:
   - POST several critical alerts quickly and confirm one summary audio event.
5. iPhone/Safari 12.1.2 check:
   - Tap `ENABLE AUDIO` once, then trigger a critical alert.
   - Confirm the reused audio element plays speech and that the silent unlock clip worked.
6. Optional polish:
   - `templates/dash.html` still hardcodes `LAST 6H`; pass `-window` through if desired.
   - `/api/notifications` currently accepts any method; restrict to GET if desired.
   - `/healthz` field `alerts` is actually the notification-history count; rename to `notifications` if desired.
   - Evaluate WebSocket payload cost: the full fragment (~122KB uncompressed) is pushed every 5s. Consider cache sharing (`force=false`), gzip HTTP polling, or payload reduction for iPhone battery/CPU.
   - Consider enforcing known categories in `NormalizeNotification` (currently lowercases arbitrary values but accepts them).
7. Commit any follow-up changes. The initial implementation is already committed as `cc6e131`; this handoff document is committed separately.

## Local Runtime Notes

- Piper is installed locally under `tools/piper/` (binary, shared libraries, espeak data, and `voices/en_US-lessac-medium.onnx`). It is intentionally git-ignored; install it locally on another machine before relying on speech.
- If Piper is missing, the server still runs; critical notifications are stored/streamed and speech failures are logged.
- Default audio directory: `$TMPDIR/duckdash-audio`.
- ntfy default: `http://192.168.1.121:8091/mallard-alerts`.
- Prometheus default: `http://192.168.1.121:9090`.
- No git repository existed before this session; it was initialized on `main` for the commit above.
