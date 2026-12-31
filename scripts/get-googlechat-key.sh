#!/usr/bin/env bash
# Copies the key of the page of Google Chat from the source code of the library
# to the file $1, for the build of bridges/googlechat. The key is public, but it
# has the form of a secret, so this repository does not contain it.
set -euo pipefail
file=$(realpath "$(dirname "$1")")/$(basename "$1")
cd "$(dirname "$0")/../bridges"
library=$(go list -f '{{.Dir}}' github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow)
key=$(sed -n 's/^\tapiKey = "\([A-Za-z0-9_-]*\)"$/\1/p' "$library/api.go")
if [ -z "$key" ]; then echo "The library of Google Chat has no key: $library/api.go" >&2; exit 1; fi
printf %s "$key" > "$file"
