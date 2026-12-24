#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
scripts/identity.sh
npm install --prefix tmp/browser --ignore-scripts --no-audit --no-fund playwright-core@1.66.1
node tmp/browser/node_modules/playwright-core/cli.js install --only-shell chromium
export NODE_PATH="$PWD/tmp/browser/node_modules" COREGO_IDENTITY_TEST=1
cleanup_test_services(){
 for id in "${redis:-}" "${objects:-}"; do
  if [[ -n "$id" ]]; then docker stop "$id" >/dev/null;fi
 done
}
trap cleanup_test_services EXIT
redis=$(docker run --rm -d -p 127.0.0.1::6379 redis:7.4-alpine)
export TEST_REDIS_URL="redis://$(docker port "$redis" 6379/tcp)"
export TEST_STORAGE_SECRET
TEST_STORAGE_SECRET=$(openssl rand -hex 20)
objects=$(docker run --rm -d -p 127.0.0.1::9000 -e MINIO_ROOT_USER=test-storage -e MINIO_ROOT_PASSWORD="$TEST_STORAGE_SECRET" \
 cgr.dev/chainguard/minio@sha256:c993248207127cc1e7d551822093bfc1c23b11b23fa27dea9b97544de95571b7 server /data)
export TEST_STORAGE_ADDR
TEST_STORAGE_ADDR=$(docker port "$objects" 9000/tcp)
curl -fs --retry 20 --retry-all-errors --retry-delay 1 "http://$TEST_STORAGE_ADDR/minio/health/ready"
if [[ $# -eq 0 ]];then make coverage-ci;else "$@";fi
