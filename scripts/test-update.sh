#!/usr/bin/env bash
# Tests deploy/update.sh with programs that take the place of curl and docker.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
mkdir -p "$root/bin" "$root/files"

# What GitHub has: the files of a version, and the name of the newest one.
publish() {
  rm -rf "$root/files" && mkdir -p "$root/files/deploy"
  cp deploy/update.sh "$root/files/deploy/"
  printf '#!/bin/sh\nmkdir -p mac state\necho "setup of %s" >> calls\n' "$1" > "$root/files/deploy/setup.sh"
  chmod +x "$root/files/deploy/setup.sh"
  tar -czf "$root/files/tutti-deploy.tar.gz" -C "$root/files/deploy" .
  echo "mac $1" > "$root/files/Tutti-mac.zip"
  echo "{\"url\": \"x\", \"tag_name\": \"v$1\", \"name\": \"v$1\"}" > "$root/files/latest"
}

cat > "$root/bin/curl" << 'END'
#!/bin/sh
# The last argument is the address, and -o names the file to write.
out=/dev/stdout
while [ $# -gt 1 ]; do
  if [ "$1" = -o ]; then out=$2; shift; fi
  shift
done
echo "curl $1" >> "$ROOT/server/calls"
cat "$ROOT/files/$(basename "$1")" > "$out" 2> /dev/null || { rm -f "$out"; exit 22; }
END
cat > "$root/bin/docker" << 'END'
#!/bin/sh
echo "docker $*" >> "$ROOT/server/calls"
case "$*" in
  "image ls"*) cat "$ROOT/images" ;;
  "compose ps -q tutti-backup") echo backup ;;
  "network inspect "*) [ "$3" = traefik ] || exit 1 ;;
esac
END
cat > "$root/bin/crontab" << 'END'
#!/bin/sh
cat "$ROOT/crontab"
END
printf '#!/bin/sh\n' > "$root/bin/flock"
chmod +x "$root/bin"/*

fail() {
  echo "test-update: $1" >&2
  cat "$root/server/calls" >&2
  exit 1
}
run() { (cd "$root/server" && ROOT=$root PATH=$root/bin:$PATH ./update.sh); }
start() {
  rm -rf "$root/server" && mkdir -p "$root/server/mac" "$root/server/state"
  cp deploy/update.sh "$root/server/"
  printf 'SITE=example.com\nTUTTI_VERSION=%s\nTUTTI_SECRET=stays\n' "$1" > "$root/server/.env"
  echo "old mac" > "$root/server/mac/Tutti.zip"
  : > "$root/server/calls"
  printf '0.1.7\n%s\n' "$1" > "$root/images"
  rm -f "$root/crontab"
}
# The line of deploy/README.md. A server can have it from an older version.
use_cron() { echo "*/5 * * * * cd $root/server && ./update.sh >> update.log 2>&1" > "$root/crontab"; }
looked() { [ -e "$root/server/state/looked" ]; }

# A newer version: backup first, then the files, then the start.
publish 0.1.12
start 0.1.9-abc1234
run > /dev/null
grep -q '^TUTTI_VERSION=0.1.12$' "$root/server/.env" || fail "the version is not in .env"
grep -q '^TUTTI_SECRET=stays$' "$root/server/.env" || fail ".env lost a line"
[ "$(cat "$root/server/mac/Tutti.zip")" = "mac 0.1.12" ] || fail "the Mac app is old"
! grep -q "Tutti.apk" "$root/server/calls" || fail "the server got the Android app, which GitHub gives"
grep -Eq '^[0-9-]+T[0-9:]+Z 0\.1\.12$' "$root/server/state/update" || fail "the page does not know the update"
! looked || fail "an update by hand counts as automatic"
grep -q 'docker pull --quiet ghcr.io/tommoulard/tutti:0.1.12$' "$root/server/calls" || fail "the image has a wrong name"
grep -q 'docker tag ghcr.io/tommoulard/tutti:0.1.12 tutti:0.1.12$' "$root/server/calls" || fail "the image has no short name"
order=$(grep -e 'docker pull' -e 'backup.sh now' -e 'setup of' -e 'compose up -d' "$root/server/calls" | cut -c1-12 | tr '\n' ',')
[ "$order" = "docker pull ,docker compo,setup of 0.1,docker compo," ] || fail "wrong order: $order"
grep -q 'docker image rm tutti:0.1.7' "$root/server/calls" || fail "the old image stays"
! grep -q 'docker image rm tutti:0.1.9-abc1234' "$root/server/calls" || fail "the version before is gone"
[ -z "$(find "$root/server" -name 'update.*' -type d)" ] || fail "the temporary folder stays"

# A version without the Mac app keeps the one that the server has.
rm "$root/files/Tutti-mac.zip"
start 0.1.9
run > /dev/null
[ "$(cat "$root/server/mac/Tutti.zip")" = "old mac" ] || fail "the Mac app is gone"

# The first start, after setup.sh: any version is newer than none.
start none
run > /dev/null
grep -q '^TUTTI_VERSION=0.1.12$' "$root/server/.env" || fail "the first start got no version"

# The same version, and an older one: nothing happens.
for version in 0.1.12 0.1.30-def5678; do
  start $version
  run
  ! grep -q docker "$root/server/calls" || fail "version $version changed"
  ! looked || fail "a look by hand counts as automatic"
done

# With the line in the crontab, the page knows that the server looks by itself.
for version in 0.1.9 0.1.12; do
  start $version
  use_cron
  run > /dev/null
  looked || fail "the page does not know that cron runs the script"
done

# A line that is off, and the script of a different folder, look for nothing here.
for line in "#*/5 * * * * cd $root/server && ./update.sh" "*/5 * * * * /opt/other/update.sh"; do
  start 0.1.12
  echo "$line" > "$root/crontab"
  run
  ! looked || fail "this line counts as automatic: $line"
done

# The real setup.sh: without the network of Traefik, nothing starts, and the
# next run tries again.
publish 0.1.12
cp deploy/setup.sh "$root/files/deploy/"
tar -czf "$root/files/tutti-deploy.tar.gz" -C "$root/files/deploy" .
start none
! run > /dev/null 2>&1 || fail "a missing network passed"
grep -q '^TUTTI_VERSION=none$' "$root/server/.env" || fail "a missing network changed the version"
! grep -q 'compose up' "$root/server/calls" || fail "Tutti started without the network"

# The commands of the landing page: setup.sh writes the network in .env.
rm "$root/server/.env"
setup() { (cd "$root/server" && ROOT=$root PATH=$root/bin:$PATH ./setup.sh "$@"); }
! setup example.com > /dev/null 2>&1 || fail "setup.sh does not see that the network is missing"
[ ! -e "$root/server/.env" ] || fail "setup.sh wrote .env without the network"
setup example.com traefik > /dev/null
run > /dev/null
grep -q '^TUTTI_TRAEFIK_NETWORK=traefik$' "$root/server/.env" || fail "the network is not in .env"
grep -q '^TUTTI_VERSION=0.1.12$' "$root/server/.env" || fail "the version did not start"

# A broken file: the old version continues.
start 0.1.9
echo "broken" > "$root/files/tutti-deploy.tar.gz"
! run > /dev/null 2>&1 || fail "a broken file passed"
grep -q '^TUTTI_VERSION=0.1.9$' "$root/server/.env" || fail "a broken file changed the version"
! grep -q docker "$root/server/calls" || fail "a broken file reached docker"

# No answer of GitHub.
start 0.1.9
use_cron
rm "$root/files/latest"
! run > /dev/null 2>&1 || fail "no answer passed"
! looked || fail "a look without an answer counts"
echo "test-update: ok"
