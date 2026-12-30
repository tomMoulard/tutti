#!/usr/bin/env bash
# Fails when the tests run less than 95% of the statements, in Go or in the
# client. "make check" writes the data. With -v, it shows the lines that no
# test runs.
set -euo pipefail
cd "$(dirname "$0")/.."
minimum=95

# The unit tests and the hubs of the browser tests both count. Generated code
# and the packages that only help the tests do not count.
go tool covdata textfmt -i=coverage/go-unit,coverage/go-e2e -o=coverage/go.txt
grep -vE '/internal/(store/db|hubtest|firebase/firebasetest|connector/contracttest|connector/email/mailtest|connector/telegram/telegramtest)/' coverage/go.txt > coverage/go.out
tail -n +2 coverage/bridges.txt >> coverage/go.out
awk -v minimum="$minimum" -v verbose="${1:-}" '
  NR > 1 { size[$1] = $2; if ($3 > 0) run[$1] = 1 }
  END {
    for (block in size) {
      total += size[block]
      if (block in run) covered += size[block]
      else if (verbose == "-v") print block, size[block] | "sort -t: -k1,1 -k2n"
    }
    close("sort -t: -k1,1 -k2n")
    if (!total) { print "There is no coverage data. Run: make check"; exit 1 }
    printf "Go:     %.2f%% of %d statements\n", 100 * covered / total, total
    exit 100 * covered / total < minimum
  }' coverage/go.out || failed=1

node -e '
  const { statements, lines } = JSON.parse(require("fs").readFileSync("coverage/client/coverage-summary.json")).total;
  console.log(`Client: ${statements.pct}% of ${statements.total} statements, ${lines.pct}% of ${lines.total} lines`);
  process.exit(Math.min(statements.pct, lines.pct) < Number(process.argv[1]) ? 1 : 0);
' "$minimum" || failed=1

if [ "${failed:-}" ]; then
  echo "The coverage is less than $minimum%. For the missing lines, run ./scripts/check-coverage.sh -v and open coverage/client/index.html." >&2
  exit 1
fi
