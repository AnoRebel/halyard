#!/usr/bin/env bash
# Installs the app in the simulator that is open and checks that it starts,
# keeps its key, answers on the network, and takes a link, also one that
# starts it. Usage, on a Mac: smoke.sh Halyard.app OUT [halyard]
# OUT gets the screenshots; halyard is the command, to look for the app with.
set -euo pipefail
app=$1 out=$2 cli=${3:-} id=net.anorebel.halyard
mkdir -p "$out"
# Prints the text in a screenshot. Here and not in a file of its own, for
# which GitHub's code scanning would need a Mac.
reader=$(mktemp -d)/read.swift
cat > "$reader" <<'SWIFT'
import AppKit
import Vision

let image = NSImage(contentsOfFile: CommandLine.arguments[1])!.cgImage(forProposedRect: nil, context: nil, hints: nil)!
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
try VNImageRequestHandler(cgImage: image).perform([request])
for line in request.results ?? [] { print(line.topCandidates(1)[0].string) }
SWIFT

fail() {
  echo "FAIL: $1"
  xcrun simctl io booted screenshot "$out/last.png" || true
  xcrun simctl spawn booted log show --last 5m --predicate 'process == "Halyard" AND NOT subsystem BEGINSWITH "com.apple"' --style compact > "$out/log.txt" 2>&1 || true
  cp ~/Library/Logs/DiagnosticReports/Halyard* "$out/" 2> /dev/null || true
  tail -20 "$out/log.txt"
  tail -40 "$out/app.log"
  exit 1
}
# Waits until the text is on screen.
sees() {
  for _ in $(seq 20); do
    xcrun simctl io booted screenshot "$out/${2// /-}.png" > /dev/null 2>&1
    if swift "$reader" "$out/${2// /-}.png" | tee "$out/screen.txt" | grep -F "$1" > /dev/null; then echo "ok   $2"; return; fi
    sleep 3
  done
  cat "$out/screen.txt"
  fail "$2: \"$1\" did not appear"
}

xcrun simctl uninstall booted $id 2> /dev/null || true
xcrun simctl install booted "$app"
xcrun simctl launch --stdout="$(pwd)/$out/app.log" --stderr="$(pwd)/$out/app.log" booted $id
sees "Send" "starts"
if grep -q "couldn't start" "$out/screen.txt"; then fail "the transfer engine did not start"; fi
data=$(xcrun simctl get_app_container booted $id data)
find "$data" -not -path "*/WebKit/*" -type f > "$out/files.txt"
[ -d "$data/Library/Application Support/halyard" ] || fail "no state folder"
[ -z "$(find "$data/Library/Application Support/halyard" -type f -perm +077 -name '*key*')" ] || fail "others can read the key"
echo "ok   keeps its state in the app's folder"
pid=$(xcrun simctl spawn booted launchctl list | awk -v id="$id" 'index($3, id) { print $1; exit }')
lsof -nP -a -p "$pid" -iUDP > "$out/ports.txt" || true
grep -q UDP "$out/ports.txt" || fail "it doesn't listen for other devices"
echo "ok   listens for other devices"
if [ -n "$cli" ]; then
  export HALYARD_FILE_KEY_STORE=1
  # The simulator shares this computer's network. Some don't let programs find
  # each other (GitHub's), so another Halyard here says whether this one does.
  peers() { "$cli" --state "$out/state" --json peers > "$out/peers.json" 2>&1 || true; grep -c '"id"' "$out/peers.json" || true; }
  before=$(peers)
  HALYARD_PEER_PORT=47999 "$cli" --state "$out/other" daemon > "$out/other.log" 2>&1 & other=$!
  sleep 5
  after=$(peers)
  kill $other
  rm -rf "$out/state" "$out/other"
  if [ "$after" = 0 ]; then echo "skip nothing can be found on this computer's network"
  elif [ "$before" = 0 ]; then cat "$out/peers.json"; fail "not found on the network"
  else echo "ok   can be found on the network"; fi
fi

# A code link: the app shows it and asks. The server is made up.
link='halyard://receive?c=17-4821-7703&s=https%3A%2F%2Fexample.invalid'
# iOS asks "Open in Halyard?" the first time; this is the answer.
xcrun simctl spawn booted defaults write com.apple.launchservices.schemeapproval \
  "com.apple.CoreSimulator.CoreSimulatorBridge-->halyard" -string $id
xcrun simctl openurl booted "$link"
sees "example.invalid" "opens a link"
xcrun simctl terminate booted $id
xcrun simctl openurl booted "$link"
sees "example.invalid" "starts with a link"
# Not grep -q: it stops reading at the match, and pipefail would see launchctl fail.
xcrun simctl spawn booted launchctl list | grep "$id" > /dev/null || fail "it is no longer running"
echo "All checks passed"
