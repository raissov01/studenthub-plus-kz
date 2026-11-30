# syntax=docker/dockerfile:1.7
# Student Hub WhatsApp bot (whatsmeow). backend/cmd/wabot is its OWN nested Go module (own go.mod, newer Go than the
# API), so the build context is that directory, not backend/:
#   docker build -f docker/wabot.Dockerfile -t studenthub-wabot:<sha> backend/cmd/wabot
# One static binary (CGO off, pure-Go sqlite). Runs as a non-root user; /data holds the session (wa.db) and qr.png.
FROM golang:1.27-alpine AS builder
WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOFLAGS="-trimpath -p=2" GOMAXPROCS=3
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags "-s -w" -o /out/wabot .

FROM alpine:3.20
# ca-certificates: WhatsApp web sockets and media over https; tzdata: Asia/Almaty
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 10002 wabot && adduser -S -D -H -u 10002 -G wabot wabot && \
    mkdir -p /data && chown wabot:wabot /data && chmod 700 /data
WORKDIR /app
COPY --from=builder /out/wabot ./wabot
ENV WA_DATA_DIR=/data
ARG BUILD_ID=dev
LABEL org.opencontainers.image.title="studenthub-wabot" org.opencontainers.image.revision=$BUILD_ID
USER wabot
VOLUME ["/data"]
CMD ["/app/wabot"]
