#!/usr/bin/env bash
# Tests deploy/backup.sh with programs that take the place of pg_dump and tar.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
mkdir -p "$root/bin"

# A database dump. With the file "fail", it stops in the middle.
cat > "$root/bin/pg_dump" << 'END'
#!/bin/sh
for arg in "$@"; do
  case "$arg" in --file=*) echo "a part of a dump" > "${arg#--file=}" ;; esac
done
echo dump >> "$ROOT/calls"
[ ! -e "$ROOT/fail" ]
END
# GNU tar exits with 1 when a file changes while it reads. The file "tar" has
# the exit code that a test wants.
cat > "$root/bin/tar" << END
#!/bin/sh
"$(command -v tar)" "\$@" || exit
[ ! -e "\$ROOT/tar" ] || exit "\$(cat "\$ROOT/tar")"
END
# The daily loop sleeps after each turn. Here the first sleep stops the loop.
printf '#!/bin/sh\nkill -TERM "$PPID"\n' > "$root/bin/sleep"
chmod +x "$root/bin"/*

fail() {
  echo "test-backup: $1" >&2
  ls "$root/backups" >&2
  cat "$root/calls" >&2
  exit 1
}
files() { find "$root/backups" -name "$1" | wc -l | tr -d ' '; }
backup() {
  ROOT=$root PATH=$root/bin:$PATH TUTTI_BACKUPS=3 TUTTI_BACKUP_TO=$root/backups TUTTI_BACKUP_FROM=$root/data \
    ./deploy/backup.sh "$@"
}
start() {
  rm -rf "$root/backups" "$root/data" "$root/fail" && mkdir -p "$root/backups" "$root/data"
  echo key > "$root/data/secret.key"
  : > "$root/calls"
}
old() { for kind in dump files.tar.gz; do echo old > "$root/backups/tutti-$1.$kind"; done; }

# A dump that stops in the middle is not a backup, and deletes no backup.
start
old 2026-01-01-030000
old 2026-01-02-030000
old 2026-01-03-030000
touch "$root/fail"
backup 2> "$root/errors" || fail "the daily loop stopped with an error"
grep -q "The backup failed" "$root/errors" || fail "a failed backup gave no message"
[ "$(files 'tutti-*.dump')" = 3 ] || fail "a failed dump changed the backups"
[ "$(files 'tutti-*.files.tar.gz')" = 3 ] || fail "a failed dump changed the files"
! backup now > /dev/null 2>&1 || fail "a failed backup passed"

# The next turn tries again, and a day with a backup gets no second one.
rm "$root/fail"
backup > /dev/null || fail "the daily loop failed"
[ "$(files "tutti-$(date +%Y-%m-%d)-*.dump")" = 1 ] || fail "no backup of today"
[ "$(files '*.part')" = 0 ] || fail "a part of a backup stays"
tar -tzf "$root/backups"/tutti-"$(date +%Y-%m-%d)"-*.files.tar.gz | grep -q secret.key || fail "the key is not in the backup"
: > "$root/calls"
backup > /dev/null
[ ! -s "$root/calls" ] || fail "a second backup on the same day"

# A bridge writes in its files during the backup: the backup is good. An error
# of tar is not.
start
echo 1 > "$root/tar"
backup > /dev/null 2>&1 || fail "the daily loop stopped"
[ "$(files "tutti-$(date +%Y-%m-%d)-*.dump")" = 1 ] || fail "a file that changed stopped the backup"
start
echo 2 > "$root/tar"
! backup now > /dev/null 2>&1 || fail "an error of tar passed"
[ "$(files 'tutti-*.dump')" = 0 ] || fail "an error of tar made a backup"
rm "$root/tar"

# Many backups of one day (one for each update) do not push out the days
# before: 3 days stay, the newest day with all its backups.
start
for day in 01 02 03 04; do old "2026-01-$day-030000"; done
old 2026-01-04-090000
old "$(date +%Y-%m-%d)-000000"
old "$(date +%Y-%m-%d)-000001"
old "$(date +%Y-%m-%d)-000002"
backup now > /dev/null
for kind in dump files.tar.gz; do
  [ "$(files "tutti-$(date +%Y-%m-%d)-*.$kind")" = 4 ] || fail "a backup of today is gone ($kind)"
  [ -e "$root/backups/tutti-2026-01-04-090000.$kind" ] || fail "the last backup of a day is gone ($kind)"
  [ ! -e "$root/backups/tutti-2026-01-04-030000.$kind" ] || fail "an old day keeps two backups ($kind)"
  [ -e "$root/backups/tutti-2026-01-03-030000.$kind" ] || fail "the third day is gone ($kind)"
  [ "$(files "tutti-*.$kind")" = 6 ] || fail "more than 3 days stay ($kind)"
done

# Each version starts the backup service again, because the old one keeps its
# old script. The database keeps running.
hash() {
  TUTTI_VERSION=$1 TUTTI_POSTGRES_PASSWORD=x TUTTI_GATE_USERS=x TUTTI_GATE_KEY=x \
    docker compose -f deploy/docker-compose.tutti.yml config --hash "$2"
}
[ -n "$(hash 1 tutti-backup)" ] || fail "no hash of the backup service"
[ "$(hash 1 tutti-backup)" = "$(hash 1 tutti-backup)" ] || fail "the same version starts the backup service again"
[ "$(hash 1 tutti-backup)" != "$(hash 2 tutti-backup)" ] || fail "a new version keeps the old backup script"
[ "$(hash 1 tutti-db)" = "$(hash 2 tutti-db)" ] || fail "a new version starts the database again"
echo "test-backup: ok"
