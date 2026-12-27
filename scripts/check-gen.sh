#!/usr/bin/env bash
# Generates the code again. Fails when the result is different from the files.
set -euo pipefail
cd "$(dirname "$0")/.."
sum() { find gen internal/store/db apps/client/src/gen -type f -print0 2>/dev/null | sort -z | xargs -0 shasum; }
before=$(sum)
make -s gen
if [ "$before" != "$(sum)" ]; then
  echo "The generated code was old. It is new now: review it and commit it." >&2
  exit 1
fi
