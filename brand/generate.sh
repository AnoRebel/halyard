#!/bin/sh
# Renders every icon Halyard ships from the two sources in this folder:
#   halyard.svg           the full-colour mark
#   halyard-symbolic.svg  one colour, for the macOS menu bar (macOS recolours it)
# Run from anywhere: sh brand/generate.sh. Needs rsvg-convert, ImageMagick, wails3.
set -eu
brand=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$brand")
mark="$brand/halyard.svg"
blue='#1f6fa8'
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# A favicon.ico with the sizes browsers ask for.
ico() {
  for s in 16 32 48; do rsvg-convert -w $s -h $s "$mark" -o "$tmp/ico-$s.png"; done
  magick "$tmp/ico-16.png" "$tmp/ico-32.png" "$tmp/ico-48.png" "$1"
}
# The mark's sails and waterline on a square with no transparency, scaled so
# they sit inside a centred circle of the given fraction of the side.
opaque() { # size fraction out
  inner=$(awk "BEGIN{printf \"%d\", $1*$2}")
  rsvg-convert -w "$inner" -h "$inner" "$mark" -o "$tmp/inner.png"
  magick -size "$1x$1" "xc:$blue" "$tmp/inner.png" -gravity center -composite -alpha off "$3"
}

# --- Web app (apps/web/public)
web="$root/apps/web/public"
cp "$mark" "$web/favicon.svg"
ico "$web/favicon.ico"
rsvg-convert -w 192 -h 192 "$mark" -o "$web/icon-192.png"
rsvg-convert -w 512 -h 512 "$mark" -o "$web/icon-512.png"
# Maskable: launchers crop to a circle 80% of the side, so the mark goes inside it.
opaque 512 0.72 "$web/icon-maskable-512.png"
# iOS fills transparency with black, then applies its own rounded mask.
opaque 180 0.92 "$web/apple-touch-icon.png"

# --- Docs site (apps/docs/public)
docs="$root/apps/docs/public"
mkdir -p "$docs"
cp "$mark" "$docs/favicon.svg"
ico "$docs/favicon.ico"

# --- Desktop app (apps/desktop/build)
build="$root/apps/desktop/build"
# Linux and Windows: the mark fills the canvas.
rsvg-convert -w 1024 -h 1024 "$mark" -o "$build/appicon.png"
# macOS: the mark on Apple's icon grid (824 px inside 1024).
rsvg-convert -w 824 -h 824 "$mark" -o "$tmp/mac-824.png"
magick -size 1024x1024 xc:none "$tmp/mac-824.png" -gravity center -composite "$tmp/mac.png"
(cd "$build" && wails3 generate icons -input appicon.png -windowsfilename windows/icon.ico -macfilename "$tmp/unused.icns" >/dev/null)
(cd "$build" && wails3 generate icons -input "$tmp/mac.png" -macfilename darwin/icons.icns -windowsfilename "$tmp/unused.ico" >/dev/null)
cp "$build/darwin/icons.icns" "$build/darwin/dmg-file-icon.icns"
cp "$tmp/mac.png" "$build/darwin/dmg-file-icon.png"
# The installer window behind the drag-to-Applications arrow.
rsvg-convert -w 96 -h 96 "$mark" -o "$tmp/mark.png"
magick -size 540x380 gradient:'#0b1520-#16324a' "$tmp/mark.png" -gravity southeast -geometry +28+24 -composite "$build/darwin/dmg-background.png"
# Tray: one colour for macOS (a template), the full-colour mark elsewhere,
# because Linux and Windows panels don't recolour and black vanishes on dark.
rsvg-convert -w 44 -h 44 "$brand/halyard-symbolic.svg" -o "$build/tray-template.png"
rsvg-convert -w 32 -h 32 "$mark" -o "$build/tray.png"
# Linux icon theme: the app icon under the application id, and the tray icon
# under the tray's name (panels such as waybar look it up by that name).
hicolor="$build/linux/icons/hicolor"
for size in 16 22 24 32 48 64 128 256 512; do
  mkdir -p "$hicolor/${size}x${size}/apps"
  rsvg-convert -w $size -h $size "$mark" -o "$hicolor/${size}x${size}/apps/net.anorebel.halyard.png"
done
for size in 22 24 32; do
  cp "$hicolor/${size}x${size}/apps/net.anorebel.halyard.png" "$hicolor/${size}x${size}/apps/Halyard.png"
done
mkdir -p "$hicolor/scalable/apps"
cp "$mark" "$hicolor/scalable/apps/net.anorebel.halyard.svg"
cp "$mark" "$hicolor/scalable/apps/Halyard.svg"

# Android (apps/desktop/build/android): the launcher crops a 108 dp square to
# its own shape, of which the middle 66 dp are always visible.
res="$build/android/app/src/main/res"
for d in mdpi:1 hdpi:1.5 xhdpi:2 xxhdpi:3 xxxhdpi:4; do
  name=${d%:*} scale=${d#*:}
  px() { awk "BEGIN{printf \"%d\", $1*$scale}"; }
  mkdir -p "$res/mipmap-$name" "$res/drawable-$name"
  rm -f "$res/mipmap-$name/ic_launcher.png" "$res/mipmap-$name/ic_launcher_round.png"
  rsvg-convert -w "$(px 62)" -h "$(px 62)" "$mark" -o "$tmp/fg.png"
  magick -size "$(px 108)x$(px 108)" xc:none "$tmp/fg.png" -gravity center -composite "$res/mipmap-$name/ic_launcher_foreground.png"
  # Status bar: Android uses only its transparency.
  rsvg-convert -w "$(px 24)" -h "$(px 24)" "$brand/halyard-symbolic.svg" -o "$res/drawable-$name/ic_stat_halyard.png"
done

# iOS (apps/desktop/build/ios): one icon, which iOS scales and rounds, and the
# mark on the launch screen.
assets="$build/ios/Assets.xcassets"
opaque 1024 0.86 "$tmp/ios.png"
magick "$tmp/ios.png" -depth 8 "$assets/AppIcon.appiconset/icon-1024.png"
for s in 2 3; do
  rsvg-convert -w $((96 * s)) -h $((96 * s)) "$mark" -o "$assets/LaunchMark.imageset/mark@${s}x.png"
done
