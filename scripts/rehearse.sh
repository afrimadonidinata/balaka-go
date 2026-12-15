#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
work=$(mktemp -d)
base=9e43b16bbff01852f737fe32a6f6c7e212870c56
sha=$(git rev-parse HEAD)
[[ "$sha" != "$base" ]] || { echo "Choose a candidate distinct from the baseline"; exit 1; }
stop() {
  if [[ -n ${pid:-} ]]; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" || true
    pid=
  fi
}
cleanup() {
  stop
  if [[ -n ${id:-} ]]; then docker stop "$id" >/dev/null; fi
  rm -rf "$work"
}
trap cleanup EXIT
mkdir "$work/base" "$work/live" "$work/recovered"
git archive "$base" | tar -x -C "$work/base"
(cd "$work/base" && go build -trimpath -buildvcs=false -ldflags "-X main.commit=$base" -o "$work/previous" ./cmd/balaka)
go build -trimpath -ldflags "-X main.commit=$sha" -o "$work/candidate" ./cmd/balaka
(cd "$work" && sha256sum previous candidate | tee builds.sha256)

POSTGRES_PASSWORD=$(openssl rand -hex 24)
export POSTGRES_PASSWORD
key=$(openssl rand -base64 32)
id=$(docker run -d --rm -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:18-alpine)
host=$(docker port "$id" 5432/tcp)
for _ in {1..60}; do
  if docker exec "$id" pg_isready -q -h 127.0.0.1 -U postgres; then break; fi
  sleep 1
done
url() { echo "postgres://postgres:$POSTGRES_PASSWORD@$host/$1?sslmode=disable"; }
db=balaka_staging
docker exec "$id" createdb -U postgres "$db"
DATABASE_URL=$(url "$db") "$work/previous" -init
STAGING_FIXTURE_URL=$(url "$db") APP_ENCRYPTION_KEY="$key" go test -tags staging -count=1 -run '^TestStagingFixture$' ./internal/web

check() {
  (cd "$work" && sha256sum -c builds.sha256)
  env -i PATH="$PATH" APP_PROFILE=staging APP_MFA_REQUIRED_ROLES='' APP_ENCRYPTION_KEY="$key" \
    APP_UPLOAD_DIR="$work/$4" DATABASE_URL="$(url "$db")" "$work/$2" &
  pid=$!
  for _ in {1..30}; do
    kill -0 "$pid"
    if curl -fs http://127.0.0.1:10000/login >/dev/null; then break; fi
    sleep 1
  done
  kill -0 "$pid"
  node browser/rehearsal.mjs "$1" "$3" "$work"
  stop
}
digest() {
  docker exec "$id" psql -XAt -v ON_ERROR_STOP=1 -U postgres -d "$db" -c '
    SELECT row_to_json(j) FROM journal_entries j ORDER BY id;
    SELECT row_to_json(t) FROM transactions t ORDER BY id;
    SELECT row_to_json(f) FROM flyway_schema_history f ORDER BY installed_rank;' | sha256sum
}
check baseline previous "$base" live
before=$(digest)
docker exec "$id" pg_dump -U postgres -Fc "$db" >"$work/before.dump"
tar -C "$work/live" -cf "$work/uploads.tar" .
(cd "$work" && sha256sum before.dump uploads.tar > backup.sha256)
check candidate candidate "$sha" live
changed=$(digest)
[[ "$changed" != "$before" ]]
start=$SECONDS
(cd "$work" && sha256sum -c backup.sha256)
db=balaka_restored
docker exec "$id" createdb -U postgres "$db"
docker exec -i "$id" pg_restore -U postgres --exit-on-error -d "$db" <"$work/before.dump"
tar -C "$work/recovered" -xf "$work/uploads.tar"
restored=$(digest)
[[ "$restored" == "$before" ]]
check restored previous "$base" recovered
echo "Staging $base → $sha → $base passed. 18 accounts, four statements, encrypted logo and journal/transaction/schema digest verified. Restore including browser checks took $((SECONDS-start))s. No cutover." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
