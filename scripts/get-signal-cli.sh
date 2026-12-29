#!/usr/bin/env bash
# Installs signal-cli, which speaks to Signal for bridges/signal, in the folder
# $1. Signal refuses an old version after some months. To update it, change the
# version and the checksum here.
set -euo pipefail
folder=$1
version=0.14.11
sum=8653c5eb2b6ca7ba7561a198142b5534b7aa082460e4080afa2968948d969c77

java=$(java -version 2>&1 | sed -n 's/.*version "\([0-9]*\).*/\1/p' || true)
if [ "${java:-0}" -lt 25 ]; then
  echo "Signal does not work yet, because Java 25 or newer is missing. On a Mac, run: brew install openjdk" >&2
fi
[ -f "$folder/lib/signal-cli-$version.jar" ] && exit 0
echo "Downloading signal-cli $version (131 MB). This occurs one time for each version."
rm -rf "$folder" "$folder.part"
mkdir -p "$folder.part"
file="$folder.part/signal-cli.tar.gz"
curl -fL --retry 3 --no-progress-meter -o "$file" "https://github.com/AsamK/signal-cli/releases/download/v$version/signal-cli-$version.tar.gz"
check=(shasum -a 256)
command -v shasum > /dev/null || check=(sha256sum) # Linux
if ! echo "$sum  $file" | "${check[@]}" -c - > /dev/null; then
  rm -r "$folder.part"
  echo "signal-cli has a wrong checksum. The next start tries again." >&2
  exit 1
fi
tar -xzf "$file" -C "$folder.part"
mv "$folder.part/signal-cli-$version" "$folder"
rm -r "$folder.part"
