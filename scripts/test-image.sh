#!/usr/bin/env bash
set -euo pipefail

image=${1:?Pass the image to test}
network=balaka-image-$$
docker network create "$network" >/dev/null
cleanup() {
  docker rm -fv "$network-app" "$network-db" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null
}
trap cleanup EXIT

POSTGRES_PASSWORD=$(openssl rand -hex 16)
export DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@db/postgres"
APP_ENCRYPTION_KEY=$(openssl rand -base64 32)
export POSTGRES_PASSWORD APP_ENCRYPTION_KEY
docker run -d --network "$network" --network-alias db --name "$network-db" \
  -e POSTGRES_PASSWORD postgres:18-alpine
for attempt in {1..30}; do
  if docker exec "$network-db" pg_isready -h 127.0.0.1 -U postgres; then break; fi
  sleep 1
done
docker run --rm --network "$network" -e DATABASE_URL "$image" -init
docker run -d --network "$network" --name "$network-app" -p 127.0.0.1::10000 \
  -e DATABASE_URL -e APP_ENCRYPTION_KEY -e APP_SETUP_ENABLED=true "$image"
addr=$(docker port "$network-app" 10000/tcp)
for attempt in {1..30}; do
  if curl -fs "http://$addr/setup" | grep -i '<form' >/dev/null; then exit 0; fi
  sleep 1
done
docker logs "$network-app"
exit 1
