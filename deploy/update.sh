#!/usr/bin/env bash
# Installs the newest published version of Tutti, when it is newer than the one
# that runs. GitHub builds a version from each commit of "main" that passes the
# tests: the image of the server on ghcr.io, and the apps in the release. The
# script makes a backup of the database before the new version starts.
# README.md explains it.
# Usage: ./update.sh
#   TUTTI_REPO  in .env: the repository with the versions. The start value is
#               tomMoulard/tutti.
set -euo pipefail
cd "$(dirname "$0")"

# A run by hand does not prove that the server looks for new versions by itself,
# so the crontab must have a line for the script in this folder.
cron_runs_this() {
  crontab -l 2> /dev/null | grep '^[^#]*update\.sh' | grep -F "${PWD##*/}" > /dev/null
}

# The script replaces its own file, so bash must read all of it first.
main() {
  # Only one update at a time.
  exec 9> .update.lock
  flock -n 9 || exit 0

  local repo now new from old image
  repo=$(sed -n 's/^TUTTI_REPO=//p' .env)
  repo=${repo:-tomMoulard/tutti}
  if [[ ! $repo =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]]; then echo "TUTTI_REPO is not a repository" >&2; exit 1; fi
  now=$(sed -n 's/^TUTTI_VERSION=\([0-9.]*\).*/\1/p' .env)
  new=$(curl -fsSL --max-time 30 -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/$repo/releases/latest" |
    tr ',' '\n' | sed -n 's/.*"tag_name": *"v\([0-9]*\.[0-9]*\.[0-9]*\)".*/\1/p' | head -n 1)
  if [ -z "$new" ]; then echo "GitHub gave no version" >&2; exit 1; fi
  # The page "Version" shows the automatic updates as running while this file is new.
  if cron_runs_this; then touch state/looked; fi
  # The last number counts the commits, so a larger one is newer. An older
  # version never replaces a newer one.
  if [ "${new##*.}" -le "${now##*.}" ] 2> /dev/null; then exit 0; fi

  echo "$(date -u +%FT%TZ) Tutti ${now:-none} becomes $new"
  tmp=$(mktemp -d ./update.XXXXXX)
  trap 'rm -rf "$tmp"' EXIT
  from=https://github.com/$repo/releases/download/v$new
  curl -fsSL --max-time 600 -o "$tmp/tutti-deploy.tar.gz" "$from/tutti-deploy.tar.gz"
  # A version without an app keeps the app that the server has.
  for file in Tutti.apk Tutti-mac.zip; do
    curl -fsSL --max-time 600 -o "$tmp/$file" "$from/$file" || rm -f "$tmp/$file"
  done
  # A file that broke on its way stops the update here.
  tar -tzf "$tmp/tutti-deploy.tar.gz" > /dev/null
  # The name of an image has no capital letter.
  image=ghcr.io/$(echo "$repo" | tr '[:upper:]' '[:lower:]'):$new
  docker pull --quiet "$image"
  docker tag "$image" "tutti:$new"
  if [ -n "$(docker compose ps -q tutti-backup)" ]; then docker compose exec -T tutti-backup /backup.sh now < /dev/null; fi
  tar -xzf "$tmp/tutti-deploy.tar.gz"
  ./setup.sh
  if [ -f "$tmp/Tutti.apk" ]; then mv "$tmp/Tutti.apk" android/Tutti.apk; fi
  if [ -f "$tmp/Tutti-mac.zip" ]; then
    mv "$tmp/Tutti-mac.zip" mac/Tutti.zip
    chmod 644 mac/Tutti.zip
  fi
  sed "s/^TUTTI_VERSION=.*/TUTTI_VERSION=$new/" .env > "$tmp/env"
  cat "$tmp/env" > .env # The file keeps its permissions.
  docker compose run --rm --no-deps -T tutti ./get-whisper.sh /data/whisper.bin < /dev/null
  docker compose up -d
  echo "$(date -u +%FT%TZ) $new" > state/update
  chmod 644 state/update

  # The version before this one stays, for the way back. The older ones go.
  docker image rm "$image" > /dev/null # The name "tutti" keeps the image.
  for old in $(docker image ls --format '{{.Tag}}' tutti); do
    case $old in "$new" | "$now" | "$now"-*) ;; *) docker image rm "tutti:$old" > /dev/null || true ;; esac
  done
  echo "$(date -u +%FT%TZ) Tutti $new runs"
}

main "$@"
exit
