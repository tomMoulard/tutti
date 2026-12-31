#!/usr/bin/env bash
# Builds the iPhone app. It needs Xcode, so the CI does it on a Mac of GitHub.
#   ./scripts/build-ios.sh           builds the app and makes sure that it is complete
#   ./scripts/build-ios.sh upload    also signs it and sends it to TestFlight
#   SERVER  the only address that the app opens
# "upload" needs a team key of App Store Connect with the role Admin, because
# Apple then makes the signing certificate and keeps it. docs/human-steps.md
# explains it.
#   APPLE_TEAM_ID, APPLE_API_ISSUER, APPLE_API_KEY_ID
#   APPLE_API_KEY   the text of the file .p8
set -euo pipefail
cd "$(dirname "$0")/.."
server=${SERVER:-https://app.tutti.cyprin.eu}
if [[ ! $server =~ ^https://[A-Za-z0-9.-]+$ ]]; then echo "SERVER is not an https address" >&2; exit 1; fi

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
build=$(git rev-list --count HEAD)

# The export signs the app with the certificate of Apple, so the archive needs none.
xcodebuild archive -quiet -project apps/ios/Tutti.xcodeproj -scheme Tutti \
  -destination 'generic/platform=iOS' -archivePath "$out/Tutti.xcarchive" -derivedDataPath "$out/data" \
  CURRENT_PROJECT_VERSION="$build" TUTTI_SERVER="${server#https://}" CODE_SIGNING_ALLOWED=NO
app=$out/Tutti.xcarchive/Products/Applications/Tutti.app
for file in Tutti page.js logins.txt Assets.car PlugIns/Notice.appex/Notice; do
  if [ ! -f "$app/$file" ]; then echo "The app has no $file" >&2; exit 1; fi
done
echo "The iPhone app, build $build"
if [ "${1:-}" != upload ]; then exit; fi

printf '%s\n' "${APPLE_API_KEY:?}" > "$out/key.p8"
# The export reads in the signature what the app may do. So the archive gets one
# without a certificate, from the inside to the outside.
sign() {
  sed "s|\$(AppIdentifierPrefix)|${APPLE_TEAM_ID:?}.|" "apps/ios/$2.entitlements" > "$out/$2.entitlements"
  codesign --force --sign - --entitlements "$out/$2.entitlements" --generate-entitlement-der "$1"
}
sign "$app/PlugIns/Notice.appex" Notice
sign "$app" App
cat > "$out/export.plist" <<END
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>destination</key><string>upload</string>
  <key>manageAppVersionAndBuildNumber</key><false/>
  <key>method</key><string>app-store-connect</string>
  <key>signingStyle</key><string>automatic</string>
  <key>teamID</key><string>${APPLE_TEAM_ID:?}</string>
</dict>
</plist>
END
xcodebuild -exportArchive -archivePath "$out/Tutti.xcarchive" -exportPath "$out/export" \
  -exportOptionsPlist "$out/export.plist" -allowProvisioningUpdates \
  -authenticationKeyPath "$out/key.p8" -authenticationKeyID "${APPLE_API_KEY_ID:?}" \
  -authenticationKeyIssuerID "${APPLE_API_ISSUER:?}"
echo "TestFlight has build $build. Apple examines it for some minutes before a phone gets it."
