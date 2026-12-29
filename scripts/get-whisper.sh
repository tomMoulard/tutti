#!/usr/bin/env bash
# Downloads the model that writes voice messages as text, to the file $1. It
# prints a hint and does nothing when a program is missing, because Tutti also
# works without this feature.
set -euo pipefail
file=$1
name=ggml-large-v3-turbo-q5_0.bin
sum=394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2

for program in whisper-cli ffmpeg; do
  if ! command -v "$program" > /dev/null; then
    echo "Voice messages stay without a text, because $program is missing. On a Mac, run: brew install whisper-cpp ffmpeg" >&2
    exit 0
  fi
done
[ -f "$file" ] && exit 0
mkdir -p "$(dirname "$file")"
echo "Downloading the speech model (574 MB). This occurs one time only."
curl -fL --retry 3 -C - --no-progress-meter -o "$file.part" "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$name"
check=(shasum -a 256)
command -v shasum > /dev/null || check=(sha256sum) # Linux
if ! echo "$sum  $file.part" | "${check[@]}" -c - > /dev/null; then
  rm "$file.part"
  echo "The speech model has a wrong checksum. The next start tries again." >&2
  exit 1
fi
mv "$file.part" "$file"
