#!/usr/bin/env bash
# Record docs/screenshot-*.png with vhs, over a fake brew (never the real one).
# Needs vhs, jq, the JetBrainsMono Nerd Font, and a font with ✔ (DejaVu Sans Mono).
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/prefix/bin" "$tmp/state" "$tmp/home"
cp scripts/screenshots/brew "$tmp/prefix/bin/brew"
go build -o "$tmp/lazybrew" ./cmd/lazybrew

# lazybrew looks in HOMEBREW_PREFIX first, so it finds the fake brew. Its own HOME
# keeps your config and launch snapshot out of the picture.
cat > "$tmp/start" <<EOF
#!/bin/sh
export HOMEBREW_PREFIX='$tmp/prefix' HOME='$tmp/home' XDG_CACHE_HOME='$tmp/home/.cache'
export SCREENSHOT_DATA='$root/scripts/screenshots/data' SCREENSHOT_STATE='$tmp/state'
exec '$tmp/lazybrew'
EOF
chmod +x "$tmp/start" "$tmp/prefix/bin/brew"

cp scripts/screenshots/screens.tape "$tmp/"
(cd "$tmp" && PATH="$tmp:$PATH" vhs screens.tape)
cp "$tmp"/screenshot-{main,taps,upgrade}.png docs/
