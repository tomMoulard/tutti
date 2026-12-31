#!/usr/bin/env bash
# Builds bin/Tutti.apk with the tools of the Android SDK only. There is no
# Gradle. The only libraries are the ones of Firebase, which can bring the
# notifications while Tutti is closed. apps/android/libraries.txt has their checksums, and
# scripts/list-android-libraries.mjs writes this list.
#   SERVER  the hosted server. The user can select one other. For a test on a phone with a cable:
#           SERVER=http://localhost:7800, and "adb reverse tcp:7800 tcp:7800"
#   OUT     the file to write, from the root of the repository
#   DEBUG   not empty: a computer can inspect the page
#   FIREBASE  the file google-services.json of the Firebase project. The start value
#           is apps/android/google-services.json. Without the file, the app keeps its own
#           connection to the server for them. docs/human-steps.md explains it.
set -euo pipefail
firebase=${FIREBASE:+$(cd "$(dirname "$FIREBASE")" && pwd)/$(basename "$FIREBASE")}
cd "$(dirname "$0")/../apps/android"
firebase=${firebase:-google-services.json}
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
mkdir -p "$out/values" "$out/raw" "$out/classes" "$out/rules" "$out/lib" ../../bin

# The libraries stay on this computer. Each build tests their checksums.
store=${XDG_CACHE_HOME:-$HOME/.cache}/tutti/android
mkdir -p "$store"
while read -r _ url; do
  file=$store/${url##*/}
  if [ ! -f "$file" ]; then
    curl --fail --silent --show-error --location --retry 3 --output "$file.$$" "$url"
    mv "$file.$$" "$file"
  fi
done < libraries.txt
sed 's|  .*/|  |' libraries.txt > "$out/sums"
if ! (cd "$store" && shasum -a 256 -c --quiet "$out/sums"); then
  echo "A library is not the one of apps/android/libraries.txt. Delete it from $store, then try again." >&2
  exit 1
fi

server=${SERVER:-https://app.tutti.cyprin.eu}
if [[ ! $server =~ ^(https://[A-Za-z0-9.-]+|http://localhost:[0-9]+)$ ]]; then echo "SERVER is not an https address" >&2; exit 1; fi
echo "<resources><string name=\"server\">$server</string></resources>" >"$out/values/server.xml"

# The plugin of Google for Gradle writes the same names from the same file:
# https://firebase.google.com/docs/android/google-services-plugin-and-file
if [ -f "$firebase" ]; then
  node -e '
    const file = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
    const app = file.client?.find((c) => c.client_info?.android_client_info?.package_name === "app.tutti");
    if (!app) throw new Error("google-services.json has no Android app with the name app.tutti");
    const values = {
      google_app_id: app.client_info.mobilesdk_app_id,
      gcm_defaultSenderId: file.project_info.project_number,
      google_api_key: app.api_key[0].current_key,
      project_id: file.project_info.project_id,
    };
    const lines = Object.entries(values).map(([name, value]) => {
      if (!/^[\w:.-]+$/.test(value)) throw new Error(`google-services.json has a wrong ${name}`);
      return `<string name="${name}" translatable="false">${value}</string>`;
    });
    console.log(`<resources>${lines.join("")}</resources>`);
  ' "$firebase" > "$out/values/firebase.xml"
else
  echo "There is no $firebase, so the app keeps its own connection for the notifications." >&2
fi

# An AAR file holds the classes, the resources, the rules for R8, and a manifest.
resources=() classes=() packages=
while read -r file; do
  name=${file%.*} from=$store/$file
  if [[ $file == *.aar ]]; then
    dir=$out/lib/$name
    mkdir -p "$dir"
    unzip -q "$from" -d "$dir"
    from=$dir/classes.jar
    # Gradle copies the entries of each library. Here a person does it.
    { grep -o 'android:name="[^"]*"' "$dir/AndroidManifest.xml" || true; } | sort -u | while read -r entry; do
      case $entry in
        # Our service takes the place of this one, and no code here uses the other two.
        *messaging.FirebaseMessagingService\" | *DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION\" | *CoreComponentFactory\") ;;
        *) grep -qF "$entry" AndroidManifest.xml || { echo "AndroidManifest.xml misses $entry of $file" >&2; exit 1; } ;;
      esac
    done
    if [ -d "$dir/res" ]; then
      "$tools/aapt2" compile --dir "$dir/res" -o "$out/lib/$name.zip"
      resources+=("$out/lib/$name.zip")
    fi
    if [ -s "$dir/R.txt" ]; then packages+=:$(sed -n 's/.*package="\([^"]*\)".*/\1/p' "$dir/AndroidManifest.xml" | head -1); fi
    if [ -f "$dir/proguard.txt" ]; then cp "$dir/proguard.txt" "$out/rules/$name.pro"; fi
    if [ ! -f "$from" ]; then continue; fi
  fi
  classes+=("$from")
done < <(awk '{print $2}' "$out/sums")

# Android installs an update only when its number is not smaller.
version=$(git rev-list --count HEAD)
"$tools/aapt2" compile --dir res -o "$out/res.zip"
cp ../apple/logins.txt "$out/raw/"
"$tools/aapt2" compile "$out"/values/*.xml "$out/raw/logins.txt" -o "$out"
"$tools/aapt2" link -o "$out/app.apk" -I "$platform" --manifest AndroidManifest.xml --java "$out/java" \
  --auto-add-overlay --extra-packages "${packages#:}" --proguard "$out/rules/manifest.pro" \
  --version-code "$version" --version-name "0.1.$version" ${DEBUG:+--debug-mode} "${resources[@]}" -R "$out/res.zip" $(printf -- '-R %s ' "$out"/*.flat)
javac --release 17 -Xlint:all,-options,-classfile -Werror -classpath "$platform:$(IFS=: && echo "${classes[*]}")" -d "$out/classes" \
  $(find src "$out/java" -name '*.java')
# R8 removes what the app does not use, so the app stays small. It keeps the
# names, so an error shows where it is. Its log has only the rules without a use.
(cd "$out/classes" && zip -qr "$out/own.jar" .)
java -cp "$tools/lib/d8.jar" com.android.tools.r8.R8 --release --min-api 29 --lib "$platform" --output "$out" \
  --no-minification --no-data-resources $(printf -- '--pg-conf %s ' rules.pro "$out"/rules/*.pro) "$out/own.jar" "${classes[@]}" > "$out/r8.log" 2>&1 \
  || { cat "$out/r8.log" >&2; exit 1; }
(cd "$out" && zip -q app.apk classes*.dex)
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
