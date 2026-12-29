#!/bin/sh
# Writes the version in the page of a web build, for "Version" in the settings,
# and the list of its files, for the service worker (public/notify.js).
# The build number is the number of commits, so a newer one is larger.
# Usage: scripts/stamp-version.sh FOLDER
# A build without Git gives TUTTI_NUMBER, TUTTI_CODE, and TUTTI_DATE.
set -eu
page="$1/index.html"
cd "$(dirname "$page")"
if [ -n "${TUTTI_NUMBER:-}" ]; then
  version=$TUTTI_NUMBER code=$TUTTI_CODE date=$TUTTI_DATE
else
  version="0.1.$(git rev-list --count HEAD)"
  code="$(git rev-parse --short HEAD)"
  [ -z "$(git status --porcelain --untracked-files=no)" ] || code="$code with changes"
  date="$(git show -s --format=%cI HEAD)"
fi
sed "s|</head>|<meta name=\"tutti-version\" content=\"$version\" data-code=\"$code\" data-date=\"$date\" /></head>|" index.html >index.html.new
mv index.html.new index.html
grep -q tutti-version index.html
find _expo assets -type f ! -name '*.map' | LC_ALL=C sort | sed 's/.*/"&"/' | paste -sd, - | sed 's/^/[/; s/$/]/' >page-files.json
