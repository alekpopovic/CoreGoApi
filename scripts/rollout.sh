#!/bin/bash
set -euo pipefail
: "${API_IMAGE:?missing immutable image}"
[[ $API_IMAGE == ghcr.io/*@sha256:* ]]
gh attestation verify "oci://$API_IMAGE" -R "$GITHUB_REPOSITORY"
compose=(docker compose --env-file /etc/corego/runtime.env -p corego -f deploy.yaml)
current=$("${compose[@]}" ps -q api)
previous=
if [[ -n "$current" ]]; then previous=$(docker inspect -f '{{.Config.Image}}' "$current"); fi
docker pull "$API_IMAGE"
"${compose[@]}" run --rm migrate
if ! "${compose[@]}" up -d --wait api || ! curl -fsS http://127.0.0.1:4000/readyz || ! curl -fsS http://127.0.0.1:4000/v1/healthcheck; then
  if [[ -n "$previous" ]]; then API_IMAGE=$previous "${compose[@]}" up -d --wait api; fi
  exit 1
fi
