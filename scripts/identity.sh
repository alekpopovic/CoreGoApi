#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Keycloak is disposable. Keep the local bootstrap secret out of source control.
umask 077
mkdir -p tmp/identity
if [[ ! -s tmp/identity/bootstrap ]]; then openssl rand -hex 32 > tmp/identity/bootstrap; fi
export COREGO_LOCAL_BOOTSTRAP
COREGO_LOCAL_BOOTSTRAP=$(cat tmp/identity/bootstrap)
docker compose -p corego-dev -f compose.identity.yaml up -d identity
python3 scripts/identity.py
