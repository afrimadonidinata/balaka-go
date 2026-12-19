#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
id=$(docker run -d --rm -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:18-alpine)
cleanup() {
  if [[ -n ${mail_project:-} ]]; then
    docker compose -p "$mail_project" down || true
  fi
  docker stop "$id" >/dev/null
}
mail_project=""
trap cleanup EXIT
if [[ ${BROWSER_TESTS:-} == 1 ]]; then
  mail_project="balaka-test-${id:0:12}"
  MAILDEV_SMTP_PORT=0 MAILDEV_WEB_PORT=0 docker compose -p "$mail_project" up -d --wait --wait-timeout 60 maildev
  smtp=$(docker compose -p "$mail_project" port maildev 1025)
  web=$(docker compose -p "$mail_project" port maildev 1080)
  export MAILDEV_SMTP_PORT="${smtp##*:}" MAILDEV_WEB_PORT="${web##*:}"
fi
for i in {1..30}; do
  if docker exec "$id" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  sleep 1
done
host=$(docker port "$id" 5432/tcp)
export TEST_DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@$host/postgres?sslmode=disable"
root=$PWD
reference() (
  cd "${BALAKA_JAVA:-$root/../balaka}"
  java -cp "$(cat "$REFERENCE_CLASSPATH")" "$root/scripts/reference/FlywayReference.java" "$host" "$@"
)
docker exec "$id" createdb -U postgres source_test
psql_source() {
  docker exec -i "$id" psql -Xq -1 -f - -v ON_ERROR_STOP=1 -U postgres source_test
}
if [[ -n ${REFERENCE_CLASSPATH:-} ]]; then
  reference seed source_test
else
  # Offline CI uses Flyway's exported V028 metadata and the same SQL.
  for migration in schema/migration/V*.sql; do
    [[ $migration == */V029__* ]] && break
    psql_source < "$migration"
  done
  psql_source < schema/testdata/history.sql
fi
psql_source < schema/testdata/ledger.sql
snapshot() {
  docker exec "$id" psql -XAt -U postgres -v ON_ERROR_STOP=1 "$1" -c "
    SELECT json_agg(h ORDER BY installed_rank) FROM flyway_schema_history h WHERE installed_rank<=26;
    SELECT id_account, sum(debit_amount-credit_amount) FROM journal_entries GROUP BY id_account ORDER BY id_account;"
}
before=$(snapshot source_test)
docker exec "$id" createdb -U postgres balaka_restore_test
docker exec "$id" pg_dump -U postgres -Fc source_test |
  docker exec -i "$id" pg_restore -U postgres --exit-on-error -d balaka_restore_test
export RESTORED_TEST_URL="postgres://postgres:$POSTGRES_PASSWORD@$host/balaka_restore_test?sslmode=disable"
docker exec "$id" createdb -U postgres balaka_web_test
export WEB_TEST_URL="postgres://postgres:$POSTGRES_PASSWORD@$host/balaka_web_test?sslmode=disable"
log=$(mktemp)
coverage_args=()
if [[ -n ${COVERPROFILE:-} ]]; then
  coverage_args=(-covermode=atomic -coverpkg=./... "-coverprofile=$COVERPROFILE")
fi
go test -count=1 -v "${coverage_args[@]}" ./... | tee "$log"
if grep -Eq '^[[:space:]]*--- SKIP:' "$log"; then
  echo "PostgreSQL suite unexpectedly skipped a test" >&2
  exit 1
fi
if [[ ${BROWSER_TESTS:-} == 1 ]]; then
  for pack in it-service coffee-shop campus online-seller; do
    grep -Fq -- "--- PASS: TestSetup/$pack (" "$log" || exit 1
    grep -Fq -- "--- PASS: TestSetup/annual-$pack (" "$log" || exit 1
    grep -Fq -- "--- PASS: TestSetup/opening-$pack (" "$log" || exit 1
  done
fi
unlink "$log"
after=$(snapshot balaka_restore_test)
if [[ "$before" != "$after" ]]; then
  echo "Original history or account balances changed during restore and upgrade" >&2
  exit 1
fi
if [[ -n ${REFERENCE_CLASSPATH:-} ]]; then
  reference validate balaka_restore_test
fi
