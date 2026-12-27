#!/usr/bin/env bash
# Installs the app on the connected emulator or phone and checks that it
# starts, takes a link, text and a file from other apps, scans, and updates.
#   smoke.sh APK [folder for screenshots and logs] [folder with a newer version]
# The Android workflow's artifact has an APK and the newer version for it.
set -euo pipefail
apk=$1 out=${2:-smoke} newer=${3:-}
app=net.anorebel.halyard
main=$app/$app.HalyardActivity
mkdir -p "$out"

finish() {
  code=$?
  [ -z "${feed:-}" ] || kill "$feed" 2>/dev/null || true
  adb exec-out screencap -p > "$out/last.png" || true
  adb logcat -d > "$out/logcat.txt" || true
  if [ $code -ne 0 ]; then
    echo "--- on screen"; cat "$out/screen.xml" 2>/dev/null | tr '>' '>\n' | grep -oE '(text|content-desc)="[^"]+"' | sort -u | head -60
    echo "--- log"; grep -E "AndroidRuntime|Halyard|Wails|GoLog|panic|SIG|DEBUG" "$out/logcat.txt" | tail -60
  fi
  exit $code
}
trap finish EXIT

running() { adb shell pidof $app > /dev/null || { echo "FAIL: Halyard is not running ($1)"; exit 1; }; }

# sees TEXT WHAT: waits until TEXT is on screen.
sees() {
  for n in $(seq 30); do
    # What uiautomator reads can stay behind what is on screen until the page moves.
    if [ $((n % 8)) -eq 0 ]; then adb shell input swipe 540 1500 540 1200 300; fi
    adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
    adb exec-out cat /sdcard/screen.xml > "$out/screen.xml" 2>/dev/null || true
    if grep -qF "$1" "$out/screen.xml"; then
      echo "ok   $2"
      adb exec-out screencap -p > "$out/${2// /-}.png"
      return
    fi
    # One that was there before hide_error_dialogs: let it be, and look again.
    if grep -qF "isn't responding" "$out/screen.xml" && ! grep -qF "Halyard isn't responding" "$out/screen.xml"; then (taps "Wait") || true; fi
    running "$2"
    sleep 2
  done
  echo "FAIL $2: \"$1\" did not appear"
  exit 1
}

# A slow emulator's own home screen can stop responding, and its dialog would
# cover Halyard. Crashes and hangs of Halyard are found in the log below.
case $(adb get-serialno) in emulator-*) adb shell settings put global hide_error_dialogs 1 ;; esac
# taps TEXT: presses what has exactly this text, scrolling down to it.
taps() {
  for _ in $(seq 15); do
    adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
    adb exec-out cat /sdcard/screen.xml > "$out/screen.xml" 2>/dev/null || true
    b=$(tr '>' '\n' < "$out/screen.xml" | grep -F -e "text=\"$1\"" -e "content-desc=\"$1\"" | sed -n 's/.*bounds="\[\([0-9]*\),\([0-9]*\)\]\[\([0-9]*\),\([0-9]*\)\]".*/\1 \2 \3 \4/p' | head -1 || true)
    if [ -n "$b" ]; then
      read -r x1 y1 x2 y2 <<< "$b"
      if [ $((y2 - y1)) -gt 40 ]; then adb shell input tap $(((x1 + x2) / 2)) $(((y1 + y2) / 2)); return; fi
    fi
    adb shell input swipe 540 1500 540 900 300
    sleep 1
  done
  echo "FAIL: nothing to tap with the text \"$1\""
  exit 1
}

# opens BUTTON TEXT WHAT: taps BUTTON until TEXT is on screen. The first tap
# may only close the tour, which covers the page on the first start.
opens() {
  for _ in 1 2 3 4; do
    taps "$1"
    for _ in 1 2 3; do
      sleep 2
      adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
      if adb exec-out cat /sdcard/screen.xml | grep -F "$2" > /dev/null; then sees "$2" "$3"; return; fi
    done
  done
  sees "$2" "$3"
}

# section NAME N: opens Settings at NAME, the Nth below the first in the list.
section() {
  opens "Settings" "Section" "opens Settings for $1"
  # The list sits right below its label. It is Android's own in older web
  # views; in newer ones it is the page's, which can't be read from here, so
  # go down to it.
  read -r x y <<< "$(tr '>' '\n' < "$out/screen.xml" | grep -F 'text="Section"' | sed -n 's/.*bounds="\[\([0-9]*\),[0-9]*\]\[[0-9]*,\([0-9]*\)\]".*/\1 \2/p' | head -1)"
  adb shell input tap $((x + 300)) $((y + 65))
  sleep 2
  adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
  adb exec-out screencap -p > "$out/settings-list.png"
  if adb exec-out cat /sdcard/screen.xml | grep -F "text=\"$1\"" > /dev/null; then taps "$1"; else for _ in $(seq "$2"); do adb shell input keyevent KEYCODE_DPAD_DOWN; done; adb shell input keyevent KEYCODE_ENTER; fi
}

adb logcat -c
adb install -r "$apk"
adb shell am start -W -n $main
# An emulator can't update its web view, and older ones come with one that is
# too old: there, Halyard has to say so.
web=$(adb shell dumpsys webviewupdate | sed -n 's/.*Current WebView package.*, \([0-9]*\)\..*/\1/p' | head -1)
echo "Android $(adb shell getprop ro.build.version.release | tr -d '\r'), web view ${web:-unknown}"
if [ -n "$web" ] && [ "$web" -lt 114 ]; then
  sees "Android System WebView" "asks for a newer web view"
  exit 0
fi
sees "Transfers" "starts"
pid=$(adb shell pidof $app)

adb shell "am start -W -a android.intent.action.VIEW -d 'halyard://receive?c=17-4821-7703&s=https://halyard.example.com' $app"
sees "17-4821-7703, using halyard.example.com" "opens a link"

# Sharing opens a panel over the other app, here Android's settings, and
# leaving it goes back there.
in_front() { adb shell dumpsys activity activities | grep -m1 -E "(topR|mR)esumedActivity" || true; }
leaves() {
  adb shell input keyevent KEYCODE_BACK
  for _ in $(seq 10); do in_front | grep -qF "$app" || { echo "ok   $1"; running "$1"; return; }; sleep 1; done
  echo "FAIL $1: Halyard is still in front"
  exit 1
}
adb shell am start -W -a android.settings.SETTINGS > /dev/null
adb shell "am start -W -n $main -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'hoist-the-sail'"
sees "hoist-the-sail" "takes shared text"
if grep -qF 'text="Transfers"' "$out/screen.xml"; then echo "FAIL: shared text opened the whole app, not the panel"; exit 1; fi
leaves "Back leaves the panel for the other app"

# A picture-like document of the shell's, shared the way other apps do it.
name=smoke-file.txt
adb shell "echo hello > /sdcard/Download/$name"
adb shell "content call --uri content://media --method scan_volume --arg external_primary" > /dev/null
id=$(adb shell "content query --uri content://media/external/file --projection _id:_display_name" | tr -d '\r' | sed -n "s/.*_id=\([0-9]*\), _display_name=$name.*/\1/p" | tail -1)
[ -n "$id" ] || { echo "FAIL: the test file is not in the media store"; exit 1; }
# -d too: am grants reading only for the data, where a real share grants the extra.
adb shell "am start -W -n $main -a android.intent.action.SEND -d content://media/external/file/$id -t text/plain --eu android.intent.extra.STREAM content://media/external/file/$id --grant-read-uri-permission"
sees "$name" "takes a shared file"
leaves "Back leaves it again"

# The other ways to quick send: a quick settings button, the icon's menu, a widget.
tile=$app/$app.HalyardTile
adb shell cmd statusbar add-tile $tile
adb shell cmd statusbar expand-settings
sleep 3
adb shell cmd statusbar click-tile $tile
sees "Send with Halyard" "opens from the quick settings"
leaves "Back leaves it for what was there"
adb shell cmd statusbar remove-tile $tile
adb shell cmd statusbar collapse
adb shell dumpsys shortcut > "$out/shortcuts.txt"
grep -qF "$app.QUICK" "$out/shortcuts.txt" || { echo "FAIL: the icon has no Send shortcut"; exit 1; }
adb shell dumpsys appwidget > "$out/widgets.txt"
grep -qF "$app.HalyardQuick" "$out/widgets.txt" || { echo "FAIL: there is no widget"; exit 1; }
echo "ok   has a shortcut and a widget"

# Back leaves the app running, and it comes back as it was.
adb shell input keyevent KEYCODE_HOME
adb shell am start -W -n $main
sees "Transfers" "comes back"
[ "$(adb shell pidof $app)" = "$pid" ] || { echo "FAIL: Halyard restarted during the test"; exit 1; }

# Scanning asks for the camera. Refused, it says what to do; allowed, it scans.
opens "Scan a QR code" "permission_deny" "asks for the camera"
button=$(grep -oE 'permission_deny[a-z_]*button' "$out/screen.xml" | head -1)
label=$(tr '>' '\n' < "$out/screen.xml" | grep "$button" | sed -n 's/.* text="\([^"]*\)".*/\1/p' | head -1)
taps "$label"
sleep 4
adb exec-out screencap -p > "$out/camera-refused.png" # the emulator can't read the text under a closed permission window
adb shell input keyevent KEYCODE_BACK
sees "Scan a QR code" "Back closes the scanner, not the app"
adb shell pm grant $app android.permission.CAMERA
opens "Scan a QR code" "Point the camera" "opens the scanner"
sleep 3
adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1
adb exec-out cat /sdcard/screen.xml > "$out/screen.xml"
adb exec-out screencap -p > "$out/scanning.png"
if grep -qE "use the camera|No camera is available|read QR codes in Halyard" "$out/screen.xml"; then echo "FAIL: the camera was allowed, but scanning doesn't work"; exit 1; fi
echo "ok   scans once allowed"
adb shell input keyevent KEYCODE_BACK
sees "Transfers" "goes on after the scanner"

# The phone's light or dark mode, also when it changes: the page and the strip
# behind the clock are both light, or both dark.
mode() {
  adb shell cmd uimode night "$1" > /dev/null
  for _ in $(seq 10); do
    sleep 2
    adb exec-out screencap > "$out/screen.raw"
    if python3 -I - "$out/screen.raw" "$1" << 'PY'; then echo "ok   follows the phone's mode, night $1"; rm "$out/screen.raw"; return; fi
import struct, sys
b = open(sys.argv[1], "rb").read()
w, h = struct.unpack("<II", b[:8])
at = lambda x, y: sum(b[len(b) - w * h * 4 + (y * w + x) * 4:][:3]) // 3
seen = at(w * 2 // 3, 12), at(8, h // 2)
print("strip and page:", seen)
sys.exit(not all(v < 60 if sys.argv[2] == "yes" else v > 200 for v in seen))
PY
  done
  echo "FAIL: the page and the strip above it don't follow night $1"
  exit 1
}
mode no
mode yes
mode no

# Another folder for received files: Halyard explains, Android's switch is
# turned on, and Android's folder picker opens by itself.
adb shell mkdir -p /sdcard/Smoke-folder
opens "Change" "Let Halyard use your folders?" "explains why it needs your files"
adb shell appops set $app MANAGE_EXTERNAL_STORAGE allow
for _ in $(seq 15); do
  sleep 2
  adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
  adb exec-out cat /sdcard/screen.xml > "$out/screen.xml" 2>/dev/null || true
  if grep -q 'package="[a-z.]*documentsui"' "$out/screen.xml"; then break; fi
done
adb exec-out screencap -p > "$out/folder-picker.png"
taps "Smoke-folder"
sleep 2
for label in "use this folder" "allow"; do
  sleep 1
  adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
  adb exec-out cat /sdcard/screen.xml > "$out/screen.xml" 2>/dev/null || true
  found=$(tr '>' '\n' < "$out/screen.xml" | grep -ioE "text=\"$label\"" | head -1 | cut -d'"' -f2 || true)
  [ -n "$found" ] || { echo "FAIL: the folder picker has no \"$label\""; exit 1; }
  taps "$found"
done
sees "/storage/emulated/0/Smoke-folder" "saves to the chosen folder"
adb shell dumpsys activity activities | grep -E "ResumedActivity" | grep -q "$app" || { echo "FAIL: choosing a folder doesn't lead back to Halyard"; exit 1; }

# Android rebuilds the window when the look of the system changes, here the
# navigation buttons. Halyard goes on in the new one.
windows() { adb logcat -d | grep -c "Wails bridge initialized" || true; }
before=$(windows)
nav=com.android.internal.systemui.navbar
if adb shell cmd overlay list | grep -qF "[x] $nav.threebutton"; then nav=$nav.gestural; else nav=$nav.threebutton; fi
adb shell cmd overlay enable-exclusive --category $nav
for _ in $(seq 15); do [ "$(windows)" -gt "$before" ] && break; sleep 1; done
[ "$(windows)" -gt "$before" ] || { echo "FAIL: the window was not rebuilt, so this checks nothing"; exit 1; }
sleep 3 # a second start of the app would end it about now
# Web views may not tell uiautomator about the page in the new window until it
# has been away, sometimes more than once.
for _ in 1 2 3 4; do
  adb shell input keyevent KEYCODE_HOME
  sleep 2
  adb shell am start -W -n $main
  sleep 4
  adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
  if adb exec-out cat /sdcard/screen.xml | grep -F "Transfers" > /dev/null; then break; fi
done
sees "Transfers" "survives a rebuilt window"
[ "$(adb shell pidof $app)" = "$pid" ] || { echo "FAIL: Halyard restarted when its window was rebuilt"; exit 1; }

# Shared while Halyard isn't running.
adb shell am force-stop $app
adb shell am start -W -a android.settings.SETTINGS > /dev/null
adb shell "am start -W -n $main -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'cast-off'"
sees "cast-off" "takes shared text at the start"

# The app lock: whatever Halyard is opened with stays behind it. Only on an
# emulator: it needs a PIN, and a real phone's own is not to be touched.
case $(adb get-serialno) in emulator-*)
  pin() {
    sees "$1" "$2"
    adb shell input text 1234
    adb shell input keyevent KEYCODE_ENTER
    sleep 3
  }
  hidden() {
    adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
    adb exec-out cat /sdcard/screen.xml > "$out/screen.xml"
    if grep -qF -e "$1" -e 'text="Transfers"' "$out/screen.xml"; then echo "FAIL: Halyard shows its page while it is locked"; exit 1; fi
  }
  adb shell svc power stayon true # or the emulator's own lock comes in between
  adb shell locksettings set-pin 1234
  adb shell am force-stop $app
  adb shell am start -W -n $main
  sees "Transfers" "opens to set the lock"
  section "App lock" 3
  taps "Lock Halyard"
  pin "Turn on the app lock" "asks before it turns the lock on"
  sees "Lock Halyard" "goes back to Settings"
  adb shell input keyevent KEYCODE_HOME
  adb shell "am start -W -n $main -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT 'secret-cargo'"
  # Right away: Android hasn't stopped the window by then.
  sees "Unlock Halyard" "asks when it comes back"
  adb shell input keyevent KEYCODE_BACK # the keyboard
  sleep 2
  adb shell input keyevent KEYCODE_BACK
  sees "Halyard is locked" "stays locked when that is cancelled"
  hidden "secret-cargo"
  taps "Unlock"
  pin "Unlock Halyard" "asks again"
  sees "secret-cargo" "shows what was shared once unlocked"
  leaves "Back leaves the panel"
  sleep 3
  adb shell am start -W -n $main
  pin "Unlock Halyard" "asks when it comes back later"
  adb shell am force-stop $app
  adb shell am start -W -n $main
  pin "Unlock Halyard" "a new start is locked"
  sees "Transfers" "opens once unlocked"
  section "App lock" 3
  taps "Lock Halyard"
  pin "Turn off the app lock" "asks before it turns the lock off"
  adb shell input keyevent KEYCODE_HOME
  adb shell am start -W -n $main
  sees "Section" "is open again without the lock"
  adb shell locksettings clear --old 1234
;; esac

# Updating: Halyard finds the newer version, downloads and checks it, and
# Android's installer puts it in. The app looks on its own port 47800, which
# adb leads to this computer.
if [ -n "$newer" ]; then
  python3 -I -m http.server 47800 --bind 127.0.0.1 --directory "$newer" > "$out/feed.log" 2>&1 & feed=$!
  adb reverse tcp:47800 tcp:47800
  adb shell am force-stop $app
  adb shell pm grant $app android.permission.POST_NOTIFICATIONS 2> /dev/null || true # Android 13 and later
  adb shell am start -W -n $main
  sees "Transfers" "opens to update"
  # A minute after the start it looks by itself, and tells the user.
  sleep 45
  sees "Update from 0.0.1 to 0.0.2" "shows what a newer version brings"
  adb shell dumpsys notification --noredact | grep -F "Halyard 0.0.2 is available" > /dev/null || { echo "FAIL: no notification about the newer version"; exit 1; }
  echo "ok   notifies about a newer version"
  taps "Not now"
  sees "Update available" "keeps a button for it"
  section "Updates" 2
  sees "Check for updates" "has Updates in Settings"
  sees "Nothing installs until you say so" "explains updates once"
  taps "Done"
  opens "Check for updates" "Halyard 0.0.2 is available" "finds a newer version"
  opens "Download" "Android asks you before" "downloads and checks it"
  # What a person allows the first time, on the page Android shows for it.
  adb shell appops set $app REQUEST_INSTALL_PACKAGES allow
  opens "Install" "Update from 0.0.1 to 0.0.2" "shows what changes first"
  taps "Update now"
  for _ in $(seq 20); do
    sleep 2
    adb shell uiautomator dump /sdcard/screen.xml > /dev/null 2>&1 || true
    adb exec-out cat /sdcard/screen.xml > "$out/screen.xml" 2>/dev/null || true
    adb exec-out screencap -p > "$out/android-asks.png"
    if grep -qiE 'package="[a-z.]*packageinstaller"' "$out/screen.xml"; then break; fi
  done
  label=$(tr '>' '\n' < "$out/screen.xml" | grep -iE 'text="(update|install)"' | sed -n 's/.* text="\([^"]*\)".*/\1/p' | head -1)
  [ -n "$label" ] || { echo "FAIL: Android's installer did not ask"; exit 1; }
  taps "$label"
  for _ in $(seq 30); do
    if adb shell dumpsys package $app | grep -q "versionName=0.0.2"; then updated=1; break; fi
    sleep 2
  done
  [ -n "${updated:-}" ] || { echo "FAIL: the newer version was not installed"; exit 1; }
  echo "ok   updates itself"
  # Android knows the version a moment before the app may start: it ends one
  # that starts while the old files go. The installer says when it is done.
  for _ in $(seq 20); do adb shell dumpsys activity activities | grep -q "InstallSuccess" && break; sleep 1; done
  sleep 5
  adb shell am start -W -n $main
  sees "Transfers" "starts after the update"
fi

# Halyard's crashes only: uiautomator, which reads the screen here, can crash too.
if adb logcat -d | grep -E "AndroidRuntime: Process: $app|: panic: |Fatal signal .*halyard|ANR in $app"; then
  echo "FAIL: a crash in the log"
  exit 1
fi
echo "All checks passed"
