#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if go_bin=$(mise which go 2>/dev/null); then
    export PATH="$(dirname "$go_bin"):$PATH"
fi
unset GOROOT
go version
go mod verify
unformatted=$(gofmt -l cmd internal docs)
if [ -n "$unformatted" ]; then
    printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
    exit 1
fi
go vet ./...
go test "$@" ./...
go build -o /dev/null ./cmd/api
