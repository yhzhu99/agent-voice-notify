#!/usr/bin/env bash
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="$REPO/goapp"
PLATFORM="${1:-darwin/universal}"

cd "$APP"
go run github.com/egoist/mygo/cmd/mygo build -platform "$PLATFORM"
