#!/bin/sh
# Makes the web icons in web/public/ from the brand PNGs in assets/:
#   assets/favicon-flat.png -> favicon-32.png, favicon-16.png (the flat mark; 3D does not read at 16 px)
#   assets/logo-3d.png      -> logo.png (the header mark, 96 px)
#   assets/apple-touch-icon.png -> apple-touch-icon.png (180 px, mark on the brand dark green)
# Replace a source PNG, run `make icons && make build`, commit. Needs sips (macOS) or magick.
set -eu
cd "$(dirname "$0")/.."
out=web/public
mkdir -p "$out"
resize() { # src size dst
  if command -v sips >/dev/null; then sips -z "$2" "$2" "$1" --out "$3" >/dev/null
  else magick "$1" -resize "$2x$2" "$3"; fi
}
resize assets/favicon-flat.png 32 "$out/favicon-32.png"
resize assets/favicon-flat.png 16 "$out/favicon-16.png"
resize assets/logo-3d.png 96 "$out/logo.png"
cp assets/apple-touch-icon.png "$out/apple-touch-icon.png"
echo "icons in $out"
