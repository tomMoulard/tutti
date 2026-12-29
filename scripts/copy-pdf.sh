#!/bin/sh
# Copies the reader of PDF files (pdf.js) into a web build. src/pdf.ts loads it
# when the user looks at a PDF. The version is in the path, so the browser can
# keep the files. The large ones, which few PDF files need, are not in the list
# of the service worker.
# Usage: scripts/copy-pdf.sh FOLDER
set -eu
from="$(dirname "$0")/../node_modules/pdfjs-dist"
version="$(sed -n 's/^ *"version": "\(.*\)".*/\1/p' "$from/package.json")"
to="$1/_expo/pdf-$version"
mkdir -p "$to" "$1/pdf-$version"
cp "$from/legacy/build/pdf.min.mjs" "$from/legacy/build/pdf.worker.min.mjs" "$from/LICENSE" "$to/"
cp -R "$from/cmaps" "$from/standard_fonts" "$from/wasm" "$1/pdf-$version/"
