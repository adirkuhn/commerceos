# The builder runs on the build machine's own platform and cross-compiles for
# the target (TARGETOS/TARGETARCH, set by buildx: linux/arm64 for an ARM64
# server) -- no emulation needed, the binaries are pure Go (CGO off).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
# goose pinned to the version in go.mod, with only its Postgres driver: the
# other drivers' tags are off, so their dependencies (and their advisories,
# #348) are not in the binary. Built in a module of its own, so the
# backend's go.mod stays the app's.
WORKDIR /tmp/goose
RUN go mod init goosebuild && \
    go get github.com/pressly/goose/v3/cmd/goose@v3.30.2 && \
    go build -trimpath -tags 'no_clickhouse no_mssql no_mysql no_sqlite3 no_libsql no_vertica no_ydb' \
      -o /goose github.com/pressly/goose/v3/cmd/goose
WORKDIR /app
COPY . .
# One go build for every program: it builds and links them in parallel,
# where a build per program ran one after the other (#367 follow-up).
RUN mkdir /out && go build -o /out/ \
      ./cmd/api \
      ./cmd/relay \
      ./cmd/scheduler \
      ./cmd/backfill-woo-sale-prices \
      ./cmd/backfill-outbox-replay \
      ./cmd/backfill-webhook-dispatch \
      ./cmd/repair-stock-review-flags \
      ./cmd/repair-partially-received-pos \
      ./cmd/repair-unmanaged-woo-stock \
      ./cmd/resync-woo-products \
      ./cmd/move-private-files \
      ./cmd/webhook-processor \
      ./cmd/webhook-forwarder \
      ./cmd/e2etenant \
      ./cmd/purgetenant

FROM alpine:3.25
# postgresql-client (psql) is only used by the migrate service, to rotate
# commerceos_app's password after goose applies 020_app_role_and_force_rls.sql
# -- see docker-compose.yml's migrate service command.
# apk upgrade: the base image's packages with every fix published since it
# was built (the image scan of #348 fails on a fixable High).
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates tzdata postgresql-client
# Every program runs as commerceos (10001), not root (#367). The stored-file
# folders belong to it, so a new volume mounted there starts owned by it;
# the compose files' media-owner service hands over files an older,
# root-run image wrote.
RUN addgroup -S -g 10001 commerceos \
 && adduser -S -D -H -h /nonexistent -s /sbin/nologin -u 10001 -G commerceos commerceos \
 && install -d -o 10001 -g 10001 /data/uploads /data/uploads-private
COPY --from=builder /out/api /api
COPY --from=builder /out/relay /relay
COPY --from=builder /out/scheduler /scheduler
COPY --from=builder /out/backfill-woo-sale-prices /backfill-woo-sale-prices
COPY --from=builder /out/backfill-outbox-replay /backfill-outbox-replay
COPY --from=builder /out/backfill-webhook-dispatch /backfill-webhook-dispatch
COPY --from=builder /out/repair-stock-review-flags /repair-stock-review-flags
COPY --from=builder /out/repair-partially-received-pos /repair-partially-received-pos
COPY --from=builder /out/repair-unmanaged-woo-stock /repair-unmanaged-woo-stock
COPY --from=builder /out/resync-woo-products /resync-woo-products
COPY --from=builder /out/move-private-files /move-private-files
COPY --from=builder /out/webhook-processor /webhook-processor
COPY --from=builder /out/webhook-forwarder /webhook-forwarder
COPY --from=builder /out/e2etenant /e2etenant
COPY --from=builder /out/purgetenant /purgetenant
COPY --from=builder /goose /goose
# Baked in so a published image migrates by itself (deploy/prod has no
# source checkout); the dev compose still mounts the live folder over it.
COPY infrastructure/db/migrations /migrations
USER 10001
# No HEALTHCHECK: one image runs every backend program (api, relay,
# scheduler, workers, the one-off commands), most without an HTTP port.
# Each service's check is in the compose files. (HEALTHCHECK NONE is no
# way out: `compose up --wait` then refuses those containers.)
CMD ["/api"]
