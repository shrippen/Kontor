#!/bin/sh
# Copies Kante's web build into the program, so pages work without the
# internet. Usage: tools/sync-kante.sh [path to Kante's docs/v1]
set -eu
src=${1:-../Kante/docs/v1}
dst=internal/web/static/kante
rm -rf "$dst"
mkdir -p "$dst/fonts"
cp "$src/shrippen.css" "$src/shrippen.js" "$src/fonts.css" "$dst/"
cp "$src"/fonts/* "$dst/fonts/"
echo "Kante from $src: $(cd "$src" && git log -1 --format=%h 2>/dev/null || echo '?')"
