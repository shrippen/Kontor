#!/usr/bin/env bash
# The demo (demo/, the QA tools) is never part of what is delivered: the image copies only
# the program, and the program knows nothing of the demo.
set -euo pipefail
cd "$(dirname "$0")/.."

# With another sign for continued lines, what follows would read them wrong.
if grep -iE '^[[:space:]]*#[[:space:]]*escape[[:space:]]*=' Dockerfile; then
    echo "demo-guard: the escape directive is not understood" >&2
    exit 1
fi

# The Dockerfile as Docker reads it: comments and empty lines dropped, continued
# lines joined, so that "COPY cmd \" + "demo ./" is one.
lines="$(grep -vE '^[[:space:]]*(#|$)' Dockerfile | sed -e ':a' -e '/\\[[:space:]]*$/{N; s/\\[[:space:]]*\n//; ba' -e '}')"

# What it takes from the repository, one source a line. Other ways to take files
# in would pass unseen, so they are refused; a mount without a type is a bind.
if grep -iE '^[[:space:]]*(add[[:space:]]|onbuild[[:space:]])|--mount|^[[:space:]]*copy[[:space:]].*\[' <<< "$lines"; then
    echo "demo-guard: only plain COPY lines can be checked" >&2
    exit 1
fi
sources="$(awk 'toupper($1) == "COPY" && $2 !~ /^--from=/ { for (i = 2; i < NF; i++) print $i }' <<< "$lines")"
allowed='^(\./)?(cmd|internal|go\.mod|go\.sum|LICENSE|entrypoint\.sh)$'
if strays="$(grep -Ev "$allowed" <<< "$sources")"; then
    echo "demo-guard: the Dockerfile copies more than the program: $strays" >&2
    exit 1
fi
if grep -rnE 'demo-password|demo/|world\.json' cmd internal; then
    echo "demo-guard: the program names the demo" >&2
    exit 1
fi
echo "demo-guard: ok"
