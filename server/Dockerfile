FROM golang:1.26-alpine AS builder

WORKDIR /src/server

COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/dearbaby-server ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget ffmpeg postgresql16-client \
    && adduser -D -u 10001 dearbaby \
    && mkdir -p /data \
    && chown dearbaby:dearbaby /data

COPY --from=builder /out/dearbaby-server /usr/local/bin/dearbaby-server

# Runtime data (config.json, SQLite fallback DB, local media, TUS staging).
# Mount a volume here so the server identity and uploads survive a restart.
ENV DATA_DIR=/data
USER dearbaby
EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 \
    CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1 || exit 1

ENTRYPOINT ["dearbaby-server"]
