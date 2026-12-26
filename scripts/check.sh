#!/usr/bin/env bash
# Offline checks: formatting, vet and tests.
set -euo pipefail
cd "$(dirname "$0")/.."
unformatted="$(gofmt -l .)"
[ -z "$unformatted" ] || { echo "gofmt needed: $unformatted" >&2; exit 1; }
go vet ./...
go test -count=1 ./...
echo "all checks passed"
