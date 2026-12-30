#!/usr/bin/env bash
# Draws each icon in PNG from apps/apple/icon.svg. It needs rsvg-convert and
# magick. Android draws its own icon from apps/android/res/drawable/bubble.xml.
set -euo pipefail
cd "$(dirname "$0")/../apps"

# An iPhone and a browser cut the corners themselves, and Apple refuses a transparent icon.
square() {
  rsvg-convert --width "$1" --height "$1" apple/icon.svg | magick - -alpha off -strip "PNG24:$2"
}
square 180 client/public/apple-touch-icon.png
square 192 client/public/icon-192.png
square 512 client/public/icon-512.png
square 1024 ios/App/Assets.xcassets/AppIcon.appiconset/icon.png

# A Mac does not cut them: the icon has its round corners and its space around.
sed 's|viewBox="[^"]*"|viewBox="-124 -124 1272 1272"|; s|<rect |<rect rx="230" |' apple/icon.svg |
  rsvg-convert --width 1024 --height 1024 --output mac/icon.png
