#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
unset GOROOT
if command -v mise >/dev/null; then export PATH="$(dirname "$(mise which go)"):$PATH"; fi
mkdir -p tmp/compat
python3 -m venv tmp/compat/venv
tmp/compat/venv/bin/python -m pip install --quiet --disable-pip-version-check -r tmp/sdk/python/requirements.txt
npm install --prefix tmp/compat --no-audit --no-fund --ignore-scripts esbuild@0.25.12 superagent@10.2.3
npm install --prefix tmp/client --no-audit --no-fund --ignore-scripts typescript@5.9.3 openapi-fetch@0.15.0
tmp/client/node_modules/.bin/tsc --strict --noEmit --target es2022 --moduleResolution node tmp/client/client.ts tests/sdk/operator.ts
NODE_PATH="$PWD/tmp/compat/node_modules" tmp/compat/node_modules/.bin/esbuild tests/sdk/client.js --bundle --platform=node --outfile=tmp/compat/client.cjs
PYTHONPATH="$PWD/tmp/sdk/python" tmp/compat/venv/bin/python tests/sdk/contract.py
