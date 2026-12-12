# syntax=docker/dockerfile:1

# Build stage. Only the API sources are copied so the image does not depend on
# the Android/WebView build or on the local Go toolchain under build/.
FROM golang:1.26.12-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY app ./app
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Runtime stage: small, non-root, no shell tooling beyond busybox.
FROM alpine:3.20
RUN apk add --no-cache ca-certificates \
    && adduser -D -H -u 10001 -s /sbin/nologin app
WORKDIR /app

COPY --from=build /out/api /app/api
# Migrations are embedded in the binary; the directory is copied as well so
# operators can inspect the exact schema shipped with this build.
COPY migrations /app/migrations

USER app
EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=5 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/api"]
CMD ["serve"]
