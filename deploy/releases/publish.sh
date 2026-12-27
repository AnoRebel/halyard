#!/bin/sh
# Sign release artifacts and lay out one channel for upload:
#
#   deploy/releases/publish.sh halyard 1.2.0 stable out/ \
#       linux/amd64=dist/halyard_linux_amd64 darwin/arm64=dist/halyard_darwin_arm64 ...
#
# (halyard is the command line, halyard-desktop the desktop and Android apps)
# writes OUTDIR/CHANNEL/latest.json (the update manifest) with every artifact
# and the signed changelog.json (core/pkg/changelog, as built for this
# release) copied beside it, ready to upload as-is to the URL the apps check. The
# signing key comes from HALYARD_RELEASE_KEY_FILE (a file) or
# HALYARD_RELEASE_KEY (its PEM text).
set -eu

[ $# -ge 5 ] || { echo "usage: $0 PRODUCT VERSION CHANNEL OUTDIR GOOS/GOARCH=FILE..." >&2; exit 2; }
product=$1 version=$2 channel=$3
mkdir -p "$4/$channel"
dir=$(cd "$4/$channel" && pwd)
shift 4

key=
if [ -n "${HALYARD_RELEASE_KEY_FILE:-}" ]; then
	key=$(cd "$(dirname "$HALYARD_RELEASE_KEY_FILE")" && pwd)/$(basename "$HALYARD_RELEASE_KEY_FILE")
fi

# Copy each artifact beside the manifest and sign the copy.
artifacts=
for a in "$@"; do
	file=${a#*=}
	cp "$file" "$dir/"
	artifacts="$artifacts ${a%%=*}=$dir/$(basename "$file")"
done

cd "$(dirname "$0")/../../core"
cp pkg/changelog/changelog.json "$dir/changelog.json"
# shellcheck disable=SC2086 # artifact paths are word-split on purpose (no spaces in release names)
go run ./cmd/halyard-release manifest ${key:+-key "$key"} -product "$product" -version "$version" -channel "$channel" \
	-changelog "$dir/changelog.json" -out "$dir/latest.json" $artifacts
echo "wrote $dir/latest.json"
