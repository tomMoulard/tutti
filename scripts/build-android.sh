#!/usr/bin/env bash
# Builds bin/Tutti.apk with the tools of the Android SDK only. There is no
# Gradle, because the app has no library.
#   SERVER  the only address that the app opens. For a test on a phone with a cable:
#           SERVER=http://localhost:7800, and "adb reverse tcp:7800 tcp:7800"
#   OUT     the file to write, from the root of the repository
#   DEBUG   not empty: a computer can inspect the page
set -euo pipefail
cd "$(dirname "$0")/../apps/android"
apk=../../${OUT:-bin/Tutti.apk}

sdk=${ANDROID_HOME:-}
for dir in "$HOME/Library/Android/sdk" /opt/homebrew/share/android-commandlinetools; do
  if [ -z "$sdk" ] && [ -d "$dir/platforms" ]; then sdk=$dir; fi
done
platform=$sdk/platforms/android-36/android.jar
tools=$(find "$sdk/build-tools" -mindepth 1 -maxdepth 1 -name '3[5-9].*' 2>/dev/null | sort -V | tail -1)
if [ ! -f "$platform" ] || [ -z "$tools" ]; then
  echo 'The Android SDK is missing. Run: sdkmanager "platforms;android-36" "build-tools;36.0.0"' >&2
  exit 1
fi

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir -p "$out/values" "$out/classes" ../../bin

server=${SERVER:-https://app.tutti.cyprin.eu}
if [[ ! $server =~ ^(https://[A-Za-z0-9.-]+|http://localhost:[0-9]+)$ ]]; then echo "SERVER is not an https address" >&2; exit 1; fi
echo "<resources><string name=\"server\">$server</string></resources>" >"$out/values/server.xml"

# Android installs an update only when its number is not smaller.
version=$(git rev-list --count HEAD)
"$tools/aapt2" compile --dir res -o "$out/res.zip"
"$tools/aapt2" compile "$out/values/server.xml" -o "$out"
"$tools/aapt2" link -o "$out/app.apk" -I "$platform" --manifest AndroidManifest.xml --java "$out/java" \
  --version-code "$version" --version-name "0.1.$version" ${DEBUG:+--debug-mode} "$out/res.zip" "$out"/*.flat
javac --release 17 -Xlint:all,-options -Werror -classpath "$platform" -d "$out/classes" \
  $(find src "$out/java" -name '*.java')
"$tools/d8" --release --min-api 29 --lib "$platform" --output "$out" $(find "$out/classes" -name '*.class')
(cd "$out" && zip -q app.apk classes.dex)
"$tools/zipalign" -f 4 "$out/app.apk" "$out/aligned.apk"

# The same key each time, or Android refuses the update.
key=$HOME/.android/debug.keystore
if [ ! -f "$key" ]; then
  mkdir -p "$HOME/.android"
  keytool -genkeypair -keystore "$key" -storepass android -keypass android -alias androiddebugkey \
    -keyalg RSA -keysize 2048 -validity 10000 -dname "CN=Android Debug,O=Android,C=US" 2>/dev/null
fi
"$tools/apksigner" sign --ks "$key" --ks-pass pass:android --out "$apk" "$out/aligned.apk"
rm -f "$apk.idsig"
echo "${OUT:-bin/Tutti.apk}, version 0.1.$version"
