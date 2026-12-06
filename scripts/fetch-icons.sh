#!/bin/sh
# Download the SVG icons of homarr-labs/dashboard-icons (MIT) into a directory.
#
# Usage: scripts/fetch-icons.sh [dest]      (default: ./icons)
#
# The collection is pinned to a commit so builds are reproducible. Bump
# ICONS_REV to pick up new icons; override it from the environment to try one.
set -eu

REPO="https://github.com/homarr-labs/dashboard-icons.git"
REV="${ICONS_REV:-a3b1928ca23eb004d33577c7473474aeb0d58bef}"
DEST="${1:-icons}"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Fetch just one commit and only the svg/ directory (skips PNG/WebP copies).
git -C "$tmp" init -q
git -C "$tmp" remote add origin "$REPO"
git -C "$tmp" sparse-checkout set svg
git -C "$tmp" fetch -q --depth 1 --filter=blob:none origin "$REV"
git -C "$tmp" checkout -q FETCH_HEAD

mkdir -p "$DEST"
rm -f "$DEST"/*.svg
cp "$tmp"/svg/*.svg "$DEST"/
cp "$tmp"/LICENSE "$DEST"/LICENSE

echo "fetched $(ls "$DEST"/*.svg | wc -l) icons ($REV) into $DEST"
