# syntax=docker/dockerfile:1

FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
COPY panels.json ./
COPY templates/ ./templates/
COPY static/ ./static/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/duck-dash .

FROM debian:bookworm-slim AS piper
ARG TARGETARCH
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
RUN arch="${TARGETARCH:-$(uname -m)}"; \
    case "$arch" in \
        amd64|x86_64) piper_arch="x86_64" ;; \
        arm64|aarch64) piper_arch="aarch64" ;; \
        arm|armv7l|armv7) piper_arch="armv7l" ;; \
        *) echo "unsupported architecture: $arch" >&2; exit 1 ;; \
    esac; \
    mkdir -p /opt/piper/voices; \
    curl -fsSL "https://github.com/rhasspy/piper/releases/download/2023.11.14-2/piper_linux_${piper_arch}.tar.gz" \
        | tar -xz -C /opt/piper --strip-components=1; \
    curl -fsSL -o /opt/piper/voices/en_US-lessac-medium.onnx \
        "https://huggingface.co/rhasspy/piper-voices/resolve/v1.0.0/en/en_US/lessac/medium/en_US-lessac-medium.onnx"; \
    curl -fsSL -o /opt/piper/voices/en_US-lessac-medium.onnx.json \
        "https://huggingface.co/rhasspy/piper-voices/resolve/v1.0.0/en/en_US/lessac/medium/en_US-lessac-medium.onnx.json"

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl libstdc++6 \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system duckdash \
    && useradd --system --gid duckdash --home-dir /app --shell /usr/sbin/nologin duckdash \
    && mkdir -p /var/lib/duckdash/audio \
    && chown -R duckdash:duckdash /var/lib/duckdash

WORKDIR /app
COPY --from=build /out/duck-dash /app/duck-dash
COPY --from=piper /opt/piper/ /app/tools/piper/
COPY .env /app/.env

ENV AUDIO_DIR=/var/lib/duckdash/audio
EXPOSE 7877
USER duckdash

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["curl", "-fsS", "http://127.0.0.1:7877/api/notifications"]

ENTRYPOINT ["/app/duck-dash"]
