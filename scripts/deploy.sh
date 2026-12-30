#!/usr/bin/env bash
# Sends the committed code to a server, builds it there, and starts it. It makes
# a backup of the database before the new version starts. deploy/README.md
# explains the rest.
# Usage: scripts/deploy.sh SSH_HOST FOLDER DOMAIN
#   SKIP_APPS  not empty: keep the Android app and the Mac app that the server has
set -euo pipefail
cd "$(dirname "$0")/.."
usage="Usage: scripts/deploy.sh SSH_HOST FOLDER DOMAIN"
host=${1:?$usage} folder=${2:?$usage} domain=${3:?$usage}

if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "Commit your changes first, because the server gets the last commit." >&2
  exit 1
fi
if [[ ! $folder$domain =~ ^[A-Za-z0-9._/-]+$ ]]; then echo "The folder or the domain has a wrong character" >&2; exit 1; fi
number=0.1.$(git rev-list --count HEAD)
code=$(git rev-parse --short HEAD)
date=$(git show -s --format=%cI HEAD)

git archive HEAD | ssh "$host" "mkdir -p $folder && cd $folder && rm -rf src.new && mkdir src.new && tar -x -C src.new"
if [ -z "${SKIP_APPS:-}" ]; then
  SERVER=https://app.tutti.$domain OUT=bin/Tutti-$domain.apk ./scripts/build-android.sh
  SERVER=https://app.tutti.$domain OUT=bin/Tutti-$domain.zip ./scripts/build-mac.sh
fi
ssh "$host" "bash -s" << END
set -euo pipefail
cd $folder
rm -rf src && mv src.new src
cp -R src/deploy/. .
./setup.sh $domain
# .env gets the new version only after the build. A build that fails then
# leaves the name of an image that exists.
export TUTTI_VERSION=$number-$code TUTTI_NUMBER=$number TUTTI_CODE=$code TUTTI_DATE=$date
docker compose build tutti < /dev/null
docker compose run --rm --no-deps -T tutti ./get-whisper.sh /data/whisper.bin < /dev/null
if [ -n "\$(docker compose ps -q tutti-backup)" ]; then docker compose exec -T tutti-backup /backup.sh now < /dev/null; fi
sed -i 's/^TUTTI_VERSION=.*/TUTTI_VERSION=$number-$code/' .env
END
if [ -z "${SKIP_APPS:-}" ]; then
  scp -q "bin/Tutti-$domain.apk" "$host:$folder/android/Tutti.apk"
  scp -q "bin/Tutti-$domain.zip" "$host:$folder/mac/Tutti.zip"
fi
ssh -n "$host" "cd $folder && docker compose up -d --no-build && docker compose ps"
echo "Tutti $number ($code) runs at https://app.tutti.$domain"
