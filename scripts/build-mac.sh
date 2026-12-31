#!/usr/bin/env bash
# Builds bin/Tutti-mac.zip, the app for a Mac with macOS 14 or newer. It needs
# only the command line tools of Xcode.
#   SERVER  the only address that the app opens
#   OUT     the file to write, from the root of the repository
#   CHECK   not empty: open the page without a window, then write bin/mac-check.png
set -euo pipefail
cd "$(dirname "$0")/.."
server=${SERVER:-https://app.tutti.cyprin.eu}
if [[ ! $server =~ ^https://[A-Za-z0-9.-]+$ ]]; then echo "SERVER is not an https address" >&2; exit 1; fi

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
app=$out/Tutti.app/Contents
mkdir -p "$app/MacOS" "$app/Resources" "$out/icon.iconset" bin
version=0.1.$(git rev-list --count HEAD)
sed "s|SERVER|${server#https://}|; s|VERSION|$version|" apps/mac/Info.plist > "$app/Info.plist"
cp apps/apple/page.js apps/apple/logins.txt "$app/Resources/"
for size in 16 32 128 256 512; do
  sips -z $size $size apps/mac/icon.png --out "$out/icon.iconset/icon_${size}x$size.png" > /dev/null
  sips -z $((size * 2)) $((size * 2)) apps/mac/icon.png --out "$out/icon.iconset/icon_${size}x$size@2x.png" > /dev/null
done
iconutil -c icns "$out/icon.iconset" -o "$app/Resources/icon.icns"

jobs=()
for cpu in arm64 x86_64; do
  swiftc -O ${CHECK:+-D CHECK} -target $cpu-apple-macos14.0 -o "$out/$cpu" apps/mac/main.swift apps/apple/*.swift apps/apple/shared/Notices.swift &
  jobs[${#jobs[@]}]=$!
done
for job in "${jobs[@]}"; do wait "$job"; done
lipo -create -output "$app/MacOS/Tutti" "$out/arm64" "$out/x86_64"
# There is no Apple certificate, so macOS asks one more question at the first start.
codesign --force --sign - "$out/Tutti.app"
if [ -n "${CHECK:-}" ]; then
  PICTURE=$PWD/bin/mac-check.png "$app/MacOS/Tutti"
  exit
fi
zip=${OUT:-bin/Tutti-mac.zip}
rm -f "$zip"
ditto -c -k --keepParent "$out/Tutti.app" "$zip"
echo "$zip, version $version"
