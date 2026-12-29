#!/bin/sh
# Prints the new things of the last commits, the newest first. Each line is the
# code of a commit, a space, and its text. The page "Version" shows the lines
# that the version of a device does not have.
set -eu
git log -300 --abbrev=10 --format='%h %s' | sed -n 's/^\([0-9a-f]*\) feat[^:]*: /\1 /p'
