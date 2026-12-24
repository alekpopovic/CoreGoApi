#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
mkdir -p tmp/dev tmp/identity
compose=(docker compose -p corego-dev -f compose.yaml -f compose.identity.yaml -f compose.dev.yaml --profile cache --profile storage --profile tools)
action=${1:-}
if [[ "$action" == reset ]];then
  [[ "${CONFIRM_RESET:-}" == corego-dev ]] || { echo "Set CONFIRM_RESET=corego-dev to remove only the corego-dev project and its volumes."; exit 2; }
  "${compose[@]}" down --volumes
  exit
fi
if [[ "$action" == stop ]];then "${compose[@]}" stop; exit; fi
if [[ "$action" == doctor ]];then
  for tool in go docker openssl node npm python3 curl;do
    command -v "$tool" >/dev/null || { echo "Missing $tool"; exit 1; }
  done
  [[ "$(go env GOVERSION)" == go1.27.5 ]] || { echo "Expected Go 1.27.5";exit 1; }
  docker info >/dev/null
  "${compose[@]}" config -q
  go run ./scripts/local doctor
  if [[ -n $("${compose[@]}" ps -q api) ]];then
    "${compose[@]}" exec -T api go run ./scripts/local doctor
    curl -fsS --max-time 4 http://127.0.0.1:4000/readyz
    echo "Local API ready"
  fi
  echo "Development prerequisites passed"
  exit
fi
if [[ "$action" == seed || "$action" == demo ]];then
  [[ -s tmp/dev/password ]] || openssl rand -hex 20 >tmp/dev/password
  "${compose[@]}" exec -T -e DEMO_ROWS="${DEMO_ROWS:-100}" api go run ./scripts/local "$action" <tmp/dev/password
  echo "Local accounts and demo organization ready. Credentials are in tmp/dev/password."
  exit
fi
[[ "$action" == up ]] || exit 2
scripts/identity.sh
[[ -s tmp/dev/mfa ]] || openssl rand -base64 32 >tmp/dev/mfa
[[ -s tmp/dev/objects ]] || openssl rand -hex 24 >tmp/dev/objects
export COREGO_LOCAL_BOOTSTRAP COREGO_LOCAL_MFA COREGO_OBJECT_SECRET
COREGO_LOCAL_BOOTSTRAP=$(cat tmp/identity/bootstrap)
COREGO_LOCAL_MFA=$(cat tmp/dev/mfa)
COREGO_OBJECT_SECRET=$(cat tmp/dev/objects)
"${compose[@]}" up -d --build --wait --wait-timeout 240
"${compose[@]}" exec -T api go run ./scripts/local bucket
echo "Development API ready on localhost port 4000"
