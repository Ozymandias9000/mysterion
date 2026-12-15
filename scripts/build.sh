#!/usr/bin/env bash
# Vet, test and build the mysterion binary to $1 (default bin/mysterion).
set -euo pipefail
cd "$(dirname "$0")/.."
out="${1:-bin/mysterion}"
go vet ./...
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w ${MYSTERION_LDFLAGS:-}" -o "$out" ./cmd/mysterion
echo "built $out"
