#!/bin/bash
# Runs in the container tutti-backup. It writes one backup each day, and keeps
# the newest ones. "/backup.sh now" writes one backup and stops.
set -euo pipefail
umask 077

backup() {
  local name
  name=/backups/tutti-$(date +%Y-%m-%d-%H%M%S)
  # The key first: a database without its key has no login.
  tar -czf "$name.files.tar.gz.part" -C /data --exclude ./whisper.bin --exclude ./whisper.bin.part .
  pg_dump --format=custom --file="$name.dump.part" tutti
  mv "$name.files.tar.gz.part" "$name.files.tar.gz"
  mv "$name.dump.part" "$name.dump"
  echo "Backup: $name.dump"
  for kind in dump files.tar.gz; do
    find /backups -name "tutti-*.$kind" | sort -r | tail -n "+$((TUTTI_BACKUPS + 1))" | xargs -r rm --
  done
}

if [ "${1:-}" = now ]; then
  backup
  exit
fi
trap 'exit 0' TERM INT
while true; do
  if ! ls "/backups/tutti-$(date +%Y-%m-%d)"-*.dump > /dev/null 2>&1; then
    rm -f /backups/*.part
    backup || echo "The backup failed. It tries again in one hour." >&2
  fi
  sleep 3600 &
  wait $!
done
