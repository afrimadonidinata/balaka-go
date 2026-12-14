#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
id=$(docker run -d --rm -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:18-alpine)
trap 'docker stop "$id" >/dev/null' EXIT
for i in {1..30}; do
  if docker exec "$id" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
export TEST_DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@$(docker port "$id" 5432/tcp)/postgres?sslmode=disable"
go test -count=1 -v ./...
