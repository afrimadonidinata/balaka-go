#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
MINIO_ROOT_USER=$(openssl rand -hex 12)
MINIO_ROOT_PASSWORD=$(openssl rand -hex 32)
export MINIO_ROOT_USER MINIO_ROOT_PASSWORD
unset AWS_PROFILE AWS_CONFIG_FILE AWS_SHARED_CREDENTIALS_FILE GOOGLE_APPLICATION_CREDENTIALS
runlog=$(mktemp)
minio=$(docker run -d --rm -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD \
  -p 127.0.0.1::9000 --entrypoint /opt/bitnami/minio/bin/minio \
  bitnamilegacy/minio:2025.7.23@sha256:8935e75fa5d11295c17171e4aa49efe390a1193cd7f12e4d21b92af9ffef09d7 server /tmp/data)
cleanup() {
  unlink "$runlog"
  if [[ -n ${pg:-} ]]; then docker stop "$pg" >/dev/null; fi
  docker stop "$minio" >/dev/null
  if [[ -n ${emulator:-} ]]; then docker stop "$emulator" >/dev/null; fi
}
trap cleanup EXIT
emulator=$(docker run -d --rm -p 127.0.0.1::4443 \
  fsouza/fake-gcs-server:1.54.0@sha256:3730da0e31f7e5186a90ec4899dc2c336104e7599df400411392ef17e684c31f \
  -scheme http -backend memory -public-host 127.0.0.1)
export TEST_MINIO="http://$(docker port "$minio" 9000/tcp)"
export STORAGE_EMULATOR_HOST="http://$(docker port "$emulator" 4443/tcp)"
export NO_PROXY=localhost,127.0.0.1 no_proxy=localhost,127.0.0.1
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS "$TEST_MINIO/minio/health/ready"
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS "$STORAGE_EMULATOR_HOST/storage/v1/b?project=test" >/dev/null
go test -count=1 -v ./internal/blob
if [[ ${1:-} == --full ]]; then
  # Use a separate bucket for the second, instrumented contract run.
  export STORAGE_COVERAGE=1
  bash scripts/test-postgres.sh | tee "$runlog"
else
  POSTGRES_PASSWORD=$(openssl rand -hex 24)
  export POSTGRES_PASSWORD
  pg=$(docker run -d --rm -e POSTGRES_PASSWORD -e POSTGRES_DB=balaka_web_test -p 127.0.0.1::5432 postgres:18-alpine)
  for _ in {1..30}; do
    if docker exec "$pg" pg_isready -q -h 127.0.0.1 -U postgres; then break; fi
    sleep 1
  done
  export WEB_TEST_URL="postgres://postgres:$POSTGRES_PASSWORD@$(docker port "$pg" 5432/tcp)/balaka_web_test?sslmode=disable"
  go test -count=1 -v ./internal/web -run '^TestSetup$/^RemoteStorage' | tee "$runlog"
fi
for driver in s3 gcs; do
  grep -Fq -- "--- PASS: TestSetup/RemoteStorage-$driver (" "$runlog"
done
