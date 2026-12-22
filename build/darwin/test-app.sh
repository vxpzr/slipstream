#!/bin/bash
# Installs Slipstream from its DMG the way a person would, opens it on a repository, and
# checks that it really works. It is meant for a throwaway Mac.
# Usage: test-app.sh <dmg> <folder for pictures>
set -euo pipefail
dmg=$1 pictures=$2
app=/Applications/Slipstream.app
work=$(mktemp -d)

ok() { echo "ok: $1"; }
fail() { echo "FAILED: $1"; screencapture -x "$pictures/mac-failed.png" || true; exit 1; }
wait_for() { for _ in $(seq 60); do if eval "$1"; then return 0; fi; sleep 0.5; done; return 1; }

[ ! -e "$app" ] || { echo "Slipstream is already installed here. Run this on another Mac."; exit 1; }

open "$dmg"
wait_for '[ -d /Volumes/Slipstream/Slipstream.app ]' || fail 'the DMG opens'
sleep 4
screencapture -x "$pictures/mac-dmg.png" || true
[ -L /Volumes/Slipstream/Applications ] || fail 'the DMG has a link to Applications'
ok 'the DMG opens, with the app and a link to Applications'

ditto /Volumes/Slipstream/Slipstream.app "$app"
hdiutil detach -quiet /Volumes/Slipstream || true
codesign --verify --deep --strict "$app" || fail 'the signature is whole'
[ "$(lipo -archs "$app/Contents/MacOS/slipstream")" = arm64 ] || fail 'it is built for Apple Silicon'
[ -s "$app/Contents/Resources/THIRD-PARTY-NOTICES.txt" ] || fail 'it includes the licences'
ok 'installs, for Apple Silicon, with its licences'

git init -q -b main "$work/corner-shop"
cd "$work/corner-shop"
echo 'const open = true' > shop.js
git add . && git -c user.name=Test -c user.email=test@example.com commit -qm 'Open the shop'
echo 'const open = false' > shop.js
cd - > /dev/null

mkdir "$work/config"
echo '{"autoUpdate":false}' > "$work/config/settings.json"
open --env SLIPSTREAM_CONFIG_DIR="$work/config" -a "$app" --args "$work/corner-shop"
# The interface asks for the repository once it has loaded, and Git then has to find it.
wait_for 'grep -q corner-shop "$work/config/recents.json" 2> /dev/null' || fail 'it opens a repository'
ok 'opens, shows its interface and finds Git'
sleep 3
screencapture -x "$pictures/mac-app.png" || true

osascript -e 'tell application "Slipstream" to quit' || true
wait_for '! pgrep -x slipstream > /dev/null' || fail 'it quits'
ok 'quits when asked'
echo 'The Mac app works.'
