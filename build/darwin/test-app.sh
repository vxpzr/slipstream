#!/bin/bash
# Installs Slipstream from its DMG the way a person would, opens it on a repository, and
# checks that it really works. Then it has an older copy update itself to the one in the DMG.
# It is meant for a throwaway Mac.
# Usage: test-app.sh <dmg> <older program> <folder for pictures>
set -euo pipefail
dmg=$1 older=$2 pictures=$3
app=/Applications/Slipstream.app
work=$(mktemp -d)

ok() { echo "ok: $1"; }
fail() { echo "FAILED: $1"; cat "$work/log" 2> /dev/null || true; screencapture -x "$pictures/mac-failed.png" || true; exit 1; }
dock_icons() { osascript -e 'tell application "System Events" to tell process "Dock" to count (UI elements of list 1 whose name is "Slipstream")' 2>&1 || true; }
# Clicks the update button, which is at the bottom left of the window of a process.
click_update() { # <process id> <mouse or events>
  local left top width height
  IFS=', ' read -r left top width height <<< "$(osascript -e "tell application \"System Events\" to tell (first process whose unix id is $1)" \
    -e 'set frontmost to true' -e 'get {position, size} of window 1' -e 'end tell')"
  [ -n "$height" ] || return 1
  local x=$((left + 103)) y=$((top + height - 75))
  echo "clicks at $x, $y with $2"
  if [ "$2" = events ]; then
    osascript -e "tell application \"System Events\" to click at {$x, $y}"
  else
    osascript -l JavaScript - "$x" "$y" << 'END'
ObjC.import('CoreGraphics')
function run([x, y]) {
  for (const type of [5, 1, 2]) { // move there, press, let go
    $.CGEventPost(0, $.CGEventCreateMouseEvent($(), type, $.CGPointMake(Number(x), Number(y)), 0))
    delay(0.2)
  }
}
END
  fi
}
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

# The older copy differs only in its program, which looks for updates on this computer.
program=$app/Contents/MacOS/slipstream
cp "$program" "$work/current"
cp "$older" "$program"
codesign --force --deep --sign - "$app"
# Keep it in the Dock, as people do, to see that its icon still leads to the app afterwards.
defaults write com.apple.dock persistent-apps -array "<dict><key>tile-data</key><dict><key>file-data</key><dict><key>_CFURLString</key><string>$app</string><key>_CFURLStringType</key><integer>0</integer></dict></dict></dict>"
defaults write com.apple.dock recent-apps -array # the first launch above left one here
killall -KILL Dock # so that it can't save its old list on the way out
sleep 4
screencapture -x "$pictures/mac-pinned.png" || true
[ "$(dock_icons)" = 1 ] || fail "the Dock starts with one icon, not $(dock_icons)"
echo '{"autoUpdate":true}' > "$work/config/settings.json"
node "$(dirname "$0")/../pretend-release.mjs" "$dmg" Slipstream-Mac-Apple-Silicon.dmg &
server=$!
trap 'kill $server 2> /dev/null || true' EXIT
wait_for 'curl -sf http://127.0.0.1:9556/latest > /dev/null' || fail 'the pretend release is there'
open --stderr "$work/log" --env SLIPSTREAM_CONFIG_DIR="$work/config" -a "$app" --args "$work/corner-shop"
wait_for 'pgrep -x slipstream > /dev/null' || fail 'the older copy opens'
old=$(pgrep -x slipstream)
wait_for 'cmp -s "$work/current" "$program"' || fail 'it puts the new version in place'
codesign --verify --deep --strict "$app" || fail 'the new signature is whole'
ok 'puts the update in place while it is open'
sleep 4
kill -0 "$old" 2> /dev/null || fail 'it waits to be told before it restarts'
screencapture -x "$pictures/mac-update-ready.png" || true
for way in mouse events; do
  click_update "$old" "$way" || true
  if wait_for '! kill -0 $old 2> /dev/null'; then break; fi
done
! kill -0 "$old" 2> /dev/null || fail 'the button restarts it'
ok 'waits for the button before it restarts'
wait_for '! kill -0 $old 2> /dev/null && [ "$(pgrep -x slipstream | wc -l)" -eq 1 ]' || fail 'it restarts into the new version'
ps -o command= -p "$(pgrep -x slipstream)" | grep -q "^$program --restarted" || fail 'the new copy runs from Applications'
ok 'closes the older copy and opens the new one'
wait_for '[ ! -e "$work/config/restart.json" ] && [ -z "$(find /Applications -maxdepth 1 -name ".slipstream-update-*")" ]' || fail 'it clears up the old copy'
! hdiutil info | grep -q slipstream-image || fail 'it closes the DMG'
ok 'leaves nothing behind'
sleep 2
screencapture -x "$pictures/mac-updated.png" || true
[ "$(dock_icons)" = 1 ] || fail "the Dock still has one icon, not $(dock_icons)"
ok 'keeps its one icon in the Dock'
osascript -e 'tell application "Slipstream" to quit' || true
wait_for '! pgrep -x slipstream > /dev/null' || fail 'the new version quits'
echo 'The Mac app works.'
