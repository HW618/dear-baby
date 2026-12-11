#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="${OD_PROTOTYPE_SOURCE:-/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes/mobile-v12}"
DEST="$ROOT/design/prototypes/mobile-v12"

if [[ ! -f "$SRC/index.html" ]]; then
  echo "design-sync: source not found: $SRC/index.html" >&2
  echo "Set OD_PROTOTYPE_SOURCE to the OpenDesign mobile-v12 directory." >&2
  exit 1
fi

mkdir -p "$DEST"
cp -f "$SRC/index.html" "$DEST/index.html"

if [[ -f "$SRC/DESIGN.md" ]]; then
  cp -f "$SRC/DESIGN.md" "$DEST/DESIGN.md"
fi

SHOTS="$(cd "$SRC/.." && pwd)/screenshots"
if compgen -G "$SHOTS/mobile-v12-*.png" > /dev/null; then
  mkdir -p "$ROOT/design/prototypes/screenshots"
  cp -f "$SHOTS"/mobile-v12-*.png "$ROOT/design/prototypes/screenshots/"
fi

echo "design-sync: copied $SRC -> $DEST"
