#!/usr/bin/env bash
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="$REPO/goapp"
PLATFORM="${1:-darwin/universal}"
SUBDIR="${PLATFORM//\//-}"

# Stage mygo build on the system temp volume so hdiutil attach never fails
# when the repository resides on an external or symlinked volume.
STAGE="$(mktemp -d "${TMPDIR:-/tmp}/avn-mygo-build.XXXXXX")"
trap 'rm -rf "$STAGE"' EXIT

cd "$APP"
go run github.com/egoist/mygo/cmd/mygo build -platform "$PLATFORM" -o "$STAGE"

mkdir -p "$APP/dist/$SUBDIR"
rm -rf "$APP/dist/$SUBDIR"
ditto "$STAGE/$SUBDIR" "$APP/dist/$SUBDIR"
echo "Output synced to $APP/dist/$SUBDIR"
