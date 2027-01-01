#!/usr/bin/env bash
# Takes the pictures of the illustrated guide (docs/guide/img) from this folder.
# Usage: tests/guide_screenshots.sh
#
# It borrows the simulated musician (musician.sh): a private sound session,
# temporary folders, invented songs. The sound card, the settings and the
# recordings of this computer are not touched. Same needs, plus ffmpeg with WebP.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# A copy, so that "musician.sh" alone does not play these scenes.
cp -r "$ROOT/tests" "$WORK/tests"
for scenes in record takes loop; do cp "$ROOT/tests/guide_scenes.mjs" "$WORK/tests/musician/guide-$scenes.mjs"; done
mkdir "$WORK/shots"
(cd "$ROOT" && go build -o "$WORK/jamcapture" .)
JAMCAPTURE="$WORK/jamcapture" SHOTS="$WORK/shots" "$WORK/tests/musician.sh" guide-takes guide-record guide-loop

for name in jamcapture-record guide-record guide-backing guide-loop guide-takes guide-mix; do
    ffmpeg -v error -y -i "$WORK/shots/$name.png" -quality 88 "$ROOT/docs/guide/img/$name.webp"
done
echo "Look at each docs/guide/img/*.webp before you commit them."
