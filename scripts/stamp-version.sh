#!/bin/sh
# Writes the version in the page of a web build, for "Version" in the settings,
# and the list of its files, for the service worker (public/notify.js).
# The build number is the number of commits, so a newer one is larger.
# Usage: scripts/stamp-version.sh FOLDER
set -eu
scripts="$(cd "$(dirname "$0")" && pwd)"
page="$1/index.html"
cd "$(dirname "$page")"
version="0.1.$(git rev-list --count HEAD)"
code="$(git rev-parse --short HEAD)"
[ -z "$(git status --porcelain --untracked-files=no)" ] || code="$code with changes"
date="$(git show -s --format=%cI HEAD)"
changes="$("$scripts/list-changes.sh" | sed 's/&/\&amp;/g; s/"/\&quot;/g; s/</\&lt;/g')"
META="<meta name=\"tutti-version\" content=\"$version\" data-code=\"$code\" data-date=\"$date\" />
<meta name=\"tutti-changes\" content=\"$changes\" />" awk '
  { at = index($0, "</head>") }
  at { print substr($0, 1, at - 1) ENVIRON["META"] substr($0, at); next }
  { print }' index.html >index.html.new
mv index.html.new index.html
grep -q tutti-version index.html
# No device keeps the page of the parts (kit/Gallery.tsx), because no user opens it.
find _expo assets -type f ! -name '*.map' ! -name 'Gallery-*' | LC_ALL=C sort | sed 's/.*/"&"/' | paste -sd, - | sed 's/^/[/; s/$/]/' >page-files.json
