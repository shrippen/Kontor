#!/usr/bin/env bash
# Kontor from source with invented music and audiobooks, for screenshots and test people.
# A tool of this repository only: never part of the image or a release.
#
#   demo/start.sh [de|en] --dir FOLDER --port N [--fresh]
#
# Builds the program and the files into FOLDER (tones are kept in
# ~/.cache/claude/kontor/demo-media), prints the address and the password, and runs in
# the foreground; ending it ends all it started. --fresh sets no password.
# Needs go, ffmpeg, openssl, python3 with mutagen, Pillow and PyYAML.
set -euo pipefail
exec python3 -B "$(dirname "$(readlink -f "$0")")/run.py" "$@"
