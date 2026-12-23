#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p tmp
unset GOROOT
if command -v mise >/dev/null; then export PATH="$(dirname "$(mise which go)"):$PATH"; fi
out=$(mktemp -d "$PWD/tmp/.sdk.XXXXXX")
for target in go python javascript postman-collection html2; do
  docker run --rm --network=none --user "$(id -u):$(id -g)" \
    -v "$PWD/docs:/spec:ro" -v "$out:/out" \
    openapitools/openapi-generator-cli@sha256:a620610d9fabf7ce05310c648417ba168125aac2f4517580030e115921ac1a52 \
    generate -g "$target" -i /spec/openapi.yaml -o "/out/$target" \
    --global-property apiTests=false,modelTests=false \
    --additional-properties=packageName=corego,projectName=corego,hideGenerationTimestamp=true
done
python3 -m compileall -q "$out/python"
python3 - "$out" <<'PY'
import json, pathlib, sys
root = pathlib.Path(sys.argv[1])
assert any(json.loads(p.read_text()).get("item") for p in (root / "postman-collection").rglob("*.json"))
assert (root / "html2/index.html").is_file()
PY
find "$out/javascript/src" -name "*.js" -exec sh -ec 'for file; do node --input-type=module --check < "$file"; done' sh {} +
sed -i "1c module api.codepop.co.rs/sdk" "$out/go/go.mod"
(cd "$out/go" && GOWORK=off go test -mod=mod ./...)
ln -sfnT "$(basename "$out")" tmp/sdk
