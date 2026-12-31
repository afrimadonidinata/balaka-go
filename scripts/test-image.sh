#!/usr/bin/env bash
set -euo pipefail

image=${1:?Pass the image to test}
repo=$(cd "$(dirname "$0")/.." && pwd)
for file in LICENSE internal/web/RegionalDigits.LICENSE; do
  docker run --rm --network none --entrypoint cat "$image" "/usr/share/licenses/balaka-go/${file##*/}" | cmp "$repo/$file" -
done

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
for _ in {1..30}; do
  if docker exec "$network-db" pg_isready -h 127.0.0.1 -U postgres; then break; fi
  sleep 1
done
docker run --rm --network "$network" -e DATABASE_URL "$image" -init
docker run -d --network "$network" --name "$network-app" -p 127.0.0.1::10000 \
  -e DATABASE_URL -e APP_ENCRYPTION_KEY -e APP_SETUP_ENABLED=auto "$image"
wait_for_page() {
  addr=$(docker port "$network-app" 10000/tcp)
  for _ in {1..30}; do
    if curl -fs "http://$addr/$1" | grep -i '<form' >/dev/null; then return 0; fi
    sleep 1
  done
  docker logs "$network-app"
  return 1
}
check_locked() {
  test "$(curl -sS -o /dev/null -w '%{http_code}' "http://$addr/setup")" = 404
}
wait_for_page setup
csrf=$(curl -fsS "http://$addr/setup" | sed -n 's/.*name="_csrf" value="\([^"]*\)".*/\1/p')
test -n "$csrf"
test "$(curl -fsS -o /dev/null -w '%{http_code}' --cookie "csrf=$csrf" \
  --data "_csrf=$csrf&username=smoke&fullName=Smoke&password=$(openssl rand -hex 16)&industryPack=it-service" \
  "http://$addr/setup")" = 303
check_locked
docker restart "$network-app" >/dev/null
wait_for_page login
check_locked
