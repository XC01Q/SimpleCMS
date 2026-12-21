# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/simplecms ./cmd/simplecms

FROM alpine:3.21

LABEL org.opencontainers.image.title="SimpleCMS" \
      org.opencontainers.image.description="Self-hosted, modular, zero-bloat CMS in Go and SQLite" \
      org.opencontainers.image.source="https://github.com/XC01Q/SimpleCMS" \
      org.opencontainers.image.licenses="MIT"

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 10001 -S simplecms \
    && adduser -u 10001 -S -G simplecms simplecms \
    && mkdir -p /data/media \
    && chown -R simplecms:simplecms /data

COPY --from=builder /out/simplecms /usr/local/bin/simplecms

USER simplecms:simplecms
VOLUME ["/data"]
EXPOSE 8080

ENV SIMPLECMS_ADDR=:8080 \
    SIMPLECMS_DB_PATH=/data/simplecms.db \
    SIMPLECMS_MEDIA_DIR=/data/media

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/simplecms"]
