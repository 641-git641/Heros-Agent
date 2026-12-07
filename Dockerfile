# syntax=docker/dockerfile:1.7
#
# Hero-Agent multi-stage image. Build one target per process:
#   docker build --target herosd -t heros/herosd .
#
# The runtime contains only the static Go binary, CA roots and timezone data.
# All services run as UID/GID 10001 and never as root.

ARG GO_VERSION=1.26.5
ARG ALPINE_VERSION=3.22

FROM golang:${GO_VERSION}-alpine AS build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
ENV CGO_ENABLED=0
ENV GOOS=linux

WORKDIR /src

RUN apk add --no-cache ca-certificates tzdata git

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

FROM build AS binaries

ARG VERSION=dev
ARG COMMIT=unknown

ENV GOFLAGS=-mod=readonly

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X github.com/641-git641/Hero-Agent/internal/version.Version=${VERSION} -X github.com/641-git641/Hero-Agent/internal/version.Commit=${COMMIT}" \
      -o /out/herosd ./cmd/herosd && \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X github.com/641-git641/Hero-Agent/internal/version.Version=${VERSION} -X github.com/641-git641/Hero-Agent/internal/version.Commit=${COMMIT}" \
      -o /out/worker ./cmd/worker && \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X github.com/641-git641/Hero-Agent/internal/version.Version=${VERSION} -X github.com/641-git641/Hero-Agent/internal/version.Commit=${COMMIT}" \
      -o /out/agentd ./cmd/agentd && \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X github.com/641-git641/Hero-Agent/internal/version.Version=${VERSION} -X github.com/641-git641/Hero-Agent/internal/version.Commit=${COMMIT}" \
      -o /out/migrate ./cmd/migrate && \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X github.com/641-git641/Hero-Agent/internal/version.Version=${VERSION} -X github.com/641-git641/Hero-Agent/internal/version.Commit=${COMMIT}" \
      -o /out/s3init ./cmd/s3init

FROM alpine:${ALPINE_VERSION} AS runtime-base

ARG VERSION=dev
ARG COMMIT=unknown

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 10001 app && \
    adduser -S -D -H -u 10001 -G app app

WORKDIR /app
USER 10001:10001

LABEL org.opencontainers.image.source="https://github.com/641-git641/Hero-Agent" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.vendor="Hero-Agent"

FROM runtime-base AS herosd

LABEL org.opencontainers.image.title="herosd" \
      org.opencontainers.image.description="Hero-Agent control plane"

COPY --from=binaries /out/herosd /usr/local/bin/herosd

EXPOSE 8080
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/herosd"]

FROM runtime-base AS worker

LABEL org.opencontainers.image.title="heros-worker" \
      org.opencontainers.image.description="Hero-Agent Temporal worker"

COPY --from=binaries /out/worker /usr/local/bin/worker

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/worker"]

FROM runtime-base AS agentd

LABEL org.opencontainers.image.title="heros-agentd" \
      org.opencontainers.image.description="Hero-Agent data-plane adapter"

COPY --from=binaries /out/agentd /usr/local/bin/agentd

EXPOSE 8090
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8090/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/agentd"]

FROM runtime-base AS migrate

LABEL org.opencontainers.image.title="heros-migrate" \
      org.opencontainers.image.description="Hero-Agent database migrations"

COPY --from=binaries /out/migrate /usr/local/bin/migrate

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/migrate"]

FROM runtime-base AS s3init

LABEL org.opencontainers.image.title="heros-s3init" \
      org.opencontainers.image.description="Hero-Agent artifact bucket bootstrap"

COPY --from=binaries /out/s3init /usr/local/bin/s3init

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/s3init"]
