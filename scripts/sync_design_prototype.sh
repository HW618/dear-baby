#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OD_ROOT="${OD_PROTOTYPE_ROOT:-/Users/user/Documents/openlist-client/design/opendesign/dear-baby-prototypes}"
MOBILE_SRC="${OD_MOBILE_SOURCE:-${OD_PROTOTYPE_SOURCE:-$OD_ROOT/mobile-v15}}"
ADMIN_SRC="${OD_ADMIN_SOURCE:-$OD_ROOT/admin-v14}"
LEGACY_MOBILE_V14_SRC="${OD_LEGACY_MOBILE_V14_SOURCE:-$OD_ROOT/mobile-v14}"
LEGACY_MOBILE_V13_SRC="${OD_LEGACY_MOBILE_V13_SOURCE:-$OD_ROOT/mobile-v13}"
LEGACY_MOBILE_SRC="${OD_LEGACY_MOBILE_SOURCE:-$OD_ROOT/mobile-v12}"
LEGACY_ADMIN_V13_SRC="${OD_LEGACY_ADMIN_V13_SOURCE:-$OD_ROOT/admin-v13}"

copy_prototype() {
  local src="$1"
  local dest="$2"
  local label="$3"

  if [[ ! -f "$src/index.html" ]]; then
    echo "design-sync: $label source not found: $src/index.html" >&2
    return 1
  fi

  mkdir -p "$dest"
  cp -f "$src/index.html" "$dest/index.html"
  if [[ -f "$src/DESIGN.md" ]]; then
    cp -f "$src/DESIGN.md" "$dest/DESIGN.md"
  fi

  local shots
  shots="$(cd "$src/.." && pwd)/screenshots"
  if compgen -G "$shots/$label-*.png" > /dev/null; then
    mkdir -p "$ROOT/design/prototypes/screenshots"
    cp -f "$shots"/"$label"-*.png "$ROOT/design/prototypes/screenshots/"
  fi

  echo "design-sync: copied $src -> $dest"
}

copy_prototype "$MOBILE_SRC" "$ROOT/design/prototypes/mobile-v15" "mobile-v15"
copy_prototype "$ADMIN_SRC" "$ROOT/design/prototypes/admin-v14" "admin-v14"

# Keep historical deliveries byte-for-byte reproducible when their OpenDesign
# sources are available. They are not required for V1.5-only environments.
if [[ -f "$LEGACY_MOBILE_V14_SRC/index.html" ]]; then
  copy_prototype "$LEGACY_MOBILE_V14_SRC" "$ROOT/design/prototypes/mobile-v14" "mobile-v14"
else
  echo "design-sync: legacy mobile-v14 source not found; keeping existing repository copy"
fi

if [[ -f "$LEGACY_MOBILE_V13_SRC/index.html" ]]; then
  copy_prototype "$LEGACY_MOBILE_V13_SRC" "$ROOT/design/prototypes/mobile-v13" "mobile-v13"
else
  echo "design-sync: legacy mobile-v13 source not found; keeping existing repository copy"
fi

if [[ -f "$LEGACY_MOBILE_SRC/index.html" ]]; then
  copy_prototype "$LEGACY_MOBILE_SRC" "$ROOT/design/prototypes/mobile-v12" "mobile-v12"
else
  echo "design-sync: legacy mobile-v12 source not found; keeping existing repository copy"
fi

if [[ -f "$LEGACY_ADMIN_V13_SRC/index.html" ]]; then
  copy_prototype "$LEGACY_ADMIN_V13_SRC" "$ROOT/design/prototypes/admin-v13" "admin-v13"
else
  echo "design-sync: legacy admin-v13 source not found; keeping existing repository copy"
fi
