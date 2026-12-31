#!/bin/bash
# Runs in the container tutti-backup. It writes one backup each day, and keeps
# the last days. "/backup.sh now" writes one backup and stops.
# TUTTI_BACKUP_TO and TUTTI_BACKUP_FROM name other folders, for the test.
set -euo pipefail
umask 077
to=${TUTTI_BACKUP_TO:-/backups}
from=${TUTTI_BACKUP_FROM:-/data}

backup() {
  local name
  name=$to/tutti-$(date +%Y-%m-%d-%H%M%S)
  # The key first: a database without its key has no login.
  # The bridges write in their files at the same time. GNU tar then writes a
  # good archive and exits with 1. A real error is 2 or more.
  tar -czf "$name.files.tar.gz.part" -C "$from" --exclude ./whisper.bin --exclude ./whisper.bin.part --exclude ./device . || [ $? -eq 1 ]
  pg_dump --format=custom --file="$name.dump.part" tutti
  mv "$name.files.tar.gz.part" "$name.files.tar.gz"
  mv "$name.dump.part" "$name.dump"
  echo "Backup: $name.dump"
  # The names sort by time. All the backups of the newest day stay, because a
  # deployment makes one before each update. An older day keeps its last one.
  for kind in dump files.tar.gz; do
    find "$to" -name "tutti-*.$kind" | sort -r | awk -v keep="$TUTTI_BACKUPS" '{
      parts = split($0, path, "/")
      day = substr(path[parts], 7, 10)
      if (day != last) { days++; last = day; if (days <= keep) next }
      if (days > 1) print
    }' | xargs -r rm --
  done
}

if [ "${1:-}" = now ]; then
  backup
  exit
fi
trap 'exit 0' TERM INT
while true; do
  if ! ls "$to/tutti-$(date +%Y-%m-%d)"-*.dump > /dev/null 2>&1; then
    rm -f "$to"/*.part
    # A new process: bash does not stop a function at an error when the
    # function is on the left of "||", and a part of a backup would get the
    # name of a complete one.
    "$0" now || echo "The backup failed. It tries again in one hour." >&2
  fi
  sleep 3600 &
  wait $!
done
