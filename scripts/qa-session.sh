#!/usr/bin/env bash
# One QA session: Kontor with the demo's invented data (demo/) and a headless Chromium,
# together in a jail with a network of its own that leads nowhere. Nothing shows on the
# desktop, nothing sounds. A tool of this repository only, never part of the image.
#
#   scripts/qa-session.sh start WORKDIR [--mobile] [--fresh] [--language de|en]
#   scripts/qa-session.sh stop WORKDIR
#
# start    builds Kontor and the files into WORKDIR/demo, then runs the session in the
#          background (one per WORKDIR, several in parallel). WORKDIR gets:
#            qa           wrapper for scripts/qactl.py (WORKDIR/qa shot | click X Y | stop ...)
#            shot-NNN.png, actions.log    kept after stop
#            demo/        all data; demo/upload/ holds what can be uploaded
#            session.log, chromium.log, demo/kontor.log, demo/net.log
#          Password: demo-password-1 (world.json). --fresh sets none: the sign-in page
#          says so, and WORKDIR/demo/kontor password sets it.
# --mobile  390x844 with touch and a phone's browser, else 1280x800; scale 1, so picture
#           pixels are click coordinates.
# Needs bwrap (user namespaces) and chromium, and what demo/start.sh needs.
set -euo pipefail
exec python3 -B "$(dirname "$(readlink -f "$0")")/qa_session.py" "$@"
