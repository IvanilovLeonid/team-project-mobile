#!/usr/bin/env bash
# Role A acceptance: start PostgreSQL + API, exercise auth, run tests.
# Run from the repository root or via: bash scripts/verify-role-a.sh
set -euo pipefail
cd "$(dirname "$0")/.."

DOCKER="${DOCKER:-docker}"
if ! command -v "$DOCKER" >/dev/null 2>&1; then
  DOCKER=/Applications/Docker.app/Contents/Resources/bin/docker
fi
if ! command -v "$DOCKER" >/dev/null 2>&1; then
  echo "FAIL: docker CLI not found" >&2
  exit 1
fi
"$DOCKER" context use desktop-linux >/dev/null 2>&1 || true

api=http://127.0.0.1:8080
password='correct horse battery staple'
jar="$(mktemp "${TMPDIR:-/tmp}/role-a-cookies.XXXXXX")"
trap 'echo "--- docker compose ps"; "$DOCKER" compose ps || true; echo "--- api logs"; "$DOCKER" compose logs --tail=100 api || true' ERR

echo "== compose config =="
"$DOCKER" compose config >/dev/null

echo "== start stack =="
"$DOCKER" compose up --build -d

echo "== wait for readiness =="
ready=0
for _ in {1..90}; do
  if curl -fsS "$api/readyz" >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
if [ "$ready" != 1 ]; then
  echo "FAIL: API did not become ready" >&2
  exit 1
fi
curl -fsS "$api/healthz"
curl -fsS "$api/readyz"

echo "== register =="
email="verify-$(date +%s)-$$@example.org"
status=$(curl -sS -o /tmp/role-a-register.json -w '%{http_code}' -c "$jar" \
  -H 'Content-Type: application/json' \
  -d "{\"email\":\"$email\",\"password\":\"$password\"}" \
  "$api/api/v1/auth/register")
if [ "$status" != 201 ]; then
  echo "FAIL: register status $status" >&2
  cat /tmp/role-a-register.json >&2 || true
  exit 1
fi

echo "== me =="
curl -fsS -b "$jar" "$api/api/v1/auth/me"

echo "== logout without CSRF (expect 403) =="
status=$(curl -sS -o /dev/null -w '%{http_code}' -b "$jar" -X POST "$api/api/v1/auth/logout")
if [ "$status" != 403 ]; then
  echo "FAIL: logout without CSRF returned $status, want 403" >&2
  exit 1
fi

echo "== logout with CSRF (expect 204) =="
csrf=$(awk '$6=="csrf" {print $7}' "$jar" | tail -1)
if [ -z "$csrf" ]; then
  echo "FAIL: csrf cookie not found" >&2
  exit 1
fi
status=$(curl -sS -o /dev/null -w '%{http_code}' -b "$jar" -X POST \
  -H "X-CSRF-Token: $csrf" "$api/api/v1/auth/logout")
if [ "$status" != 204 ]; then
  echo "FAIL: logout returned $status, want 204" >&2
  exit 1
fi

echo "== me after logout (expect 401) =="
status=$(curl -sS -o /dev/null -w '%{http_code}' -b "$jar" "$api/api/v1/auth/me")
if [ "$status" != 401 ]; then
  echo "FAIL: me after logout returned $status, want 401" >&2
  exit 1
fi

echo "== rate limit (expect 401 x5 then 429) =="
rate_email="rate-$(date +%s)-$$@example.org"
for i in {1..6}; do
  status=$(curl -sS -o /dev/null -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    -d "{\"email\":\"$rate_email\",\"password\":\"wrong-password\"}" \
    "$api/api/v1/auth/login")
  if [ "$i" -le 5 ] && [ "$status" != 401 ]; then
    echo "FAIL: attempt $i returned $status, want 401" >&2
    exit 1
  fi
  if [ "$i" -eq 6 ] && [ "$status" != 429 ]; then
    echo "FAIL: attempt 6 returned $status, want 429" >&2
    exit 1
  fi
done

echo "== database tables =="
"$DOCKER" compose exec -T -e PGPASSWORD=hotel_local_password postgres \
  psql -U hotel -d hotel -c '\dt'

echo "== go tests =="
GO="${GO:-}"
if [ -z "$GO" ]; then
  if [ -x build/tools/go1.26.12/bin/go ]; then
    GO=build/tools/go1.26.12/bin/go
  else
    GO=go
  fi
fi
"$GO" test -race -count=1 ./...
"$GO" vet ./...
"$GO" build -o "${TMPDIR:-/tmp}/role-a-api" ./cmd/api
"$GO" test -count=1 ./engine

echo "== integration test =="
TEST_DATABASE_URL="${TEST_DATABASE_URL:-postgres://hotel:hotel_local_password@127.0.0.1:5432/hotel?sslmode=disable}" \
  "$GO" test -tags integration -count=1 ./internal/auth -run TestPostgresRepository -v

echo "== govulncheck =="
"$GO" run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...

echo
echo "PASS: Role A smoke and acceptance checks completed."
echo "Stack is still running. Stop with: $DOCKER compose down"
