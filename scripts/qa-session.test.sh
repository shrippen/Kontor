#!/usr/bin/env bash
# Test of scripts/qa-session.sh, scripts/qactl.py and demo/: the data folders, the walls
# around the session, pictures, clicks and text, two sessions beside each other, no process
# left. Needs what qa-session.sh needs; takes a few minutes.
#
#   scripts/qa-session.test.sh
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
base="${TMPDIR:-$HOME/.cache/claude/kontor/qa-test}"
mkdir -p "$base"
work="$(mktemp -d -p "$base" t.XXXXXX)"
session="$root/scripts/qa-session.sh"
password="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["demo_password"])' "$root/demo/world.json")"
export QA_TEST=1
sessions=()
cleanup() {
    for s in "${sessions[@]}"; do
        "$session" stop "$s" > /dev/null 2>&1 || true
    done
    rm -rf "$work"
}
trap cleanup EXIT

DESKTOP_SIZE="1280 800"
MOBILE_SIZE="390 844"

fail() {
    echo "FAIL: $*"
    exit 1
}

# Width and height of a PNG, from its header.
size_of() {
    python3 -c 'import struct,sys; print(*struct.unpack(">II", open(sys.argv[1],"rb").read(24)[16:]))' "$1"
}

# All processes below $1, itself included.
tree_of() {
    local pid
    echo "$1"
    for pid in $(pgrep -P "$1" || true); do
        tree_of "$pid"
    done
}

"$root/scripts/demo-guard.sh"

# The demo clears only folders it made: a folder of someone else stays as it is.
mkdir -p "$work/other/library"
touch "$work/other/library/keep"
! "$root/demo/start.sh" --dir "$work/other" --port 1 > /dev/null 2>&1 || fail "the demo ran in a full folder"
[ -f "$work/other/library/keep" ] || fail "the demo removed a file that was not its own"
# The profile mark on its own: nothing else in the folder stands in the way.
mkdir -p "$work/mine/profile"
touch "$work/mine/profile/keep"
sessions+=("$work/mine") # stopped at the end, should it start all the same
! "$session" start "$work/mine" > /dev/null 2>&1 || fail "a session started in a folder of someone else"
[ -f "$work/mine/profile/keep" ] || fail "the session removed a profile that was not its own"
mkdir -p "$work/theirs/demo"
touch "$work/theirs/demo/other"
said="$("$session" start "$work/theirs" 2>&1 > /dev/null)" && fail "a session started over a demo of someone else"
[[ "$said" != *Traceback* ]] || fail "a refusal ends in a traceback"
echo "ok: foreign folders stay"

a="$work/a"
b="$work/b"
sessions+=("$a" "$b")
"$session" start "$a" > /dev/null
"$session" start "$b" --mobile --fresh --language en > /dev/null
echo "ok: two sessions"

# --- Data: all of it under the work folder.
for folder in library inbox/preview inbox/auto trash upload audiobooks/Audiobooks; do
    [ -d "$a/demo/$folder" ] || fail "no demo/$folder"
done
[ -n "$(ls "$a/demo/library")" ] || fail "the library is empty"
python3 - "$a/demo" <<'PY' || fail "kontor.yaml names a folder outside the work folder"
import sys, yaml
root = sys.argv[1]
settings = yaml.safe_load(open(f"{root}/config/kontor.yaml"))
folders = [settings[k] for k in ("inbox", "library", "trash")]
folders += [lib[k] for lib in settings["libraries"] for k in ("library", "trash")]
assert not settings["read_only"] and all(f.startswith(root + "/") for f in folders)
PY
echo "ok: data folders"

# --- Walls: no network but the session's own, and the fake services refuse all else.
kontor="$(pgrep -f "^$a/demo/bin/kontor serve")" || fail "Kontor does not run"
inside=(nsenter --preserve-credentials -U -n -t "$kontor")
# curl with exactly the environment Kontor has.
sed 's|[^ ]*/bin/kontor "\$@"|curl -sS -m 10 "$@"|' "$a/demo/kontor" > "$work/as-kontor"
grep -q 'HTTPS_PROXY=http://127.0.0.1:' "$work/as-kontor" || fail "Kontor has no proxy"
grep -q "HOME=$a/demo/home" "$work/as-kontor" || fail "Kontor's HOME is not in the work folder"
"${inside[@]}" sh "$work/as-kontor" https://musicbrainz.org/ws/2/label?query=x | grep -q labels \
    || fail "the fake MusicBrainz does not answer"
! "${inside[@]}" sh "$work/as-kontor" https://example.com > /dev/null 2>&1 || fail "Kontor reached example.com"
grep -q '^DENY example.com:443' "$a/demo/net.log" || fail "the request was not refused by the demo"
! "${inside[@]}" curl -s -m 10 --noproxy '*' http://1.1.1.1 > /dev/null 2>&1 \
    || fail "the session has a way out past the proxy"
for address in https://example.com http://1.1.1.1; do
    said="$(python3 -B -c 'import sys; sys.path.insert(0, sys.argv[1]); import qactl; from pathlib import Path
print(qactl.ask(Path(sys.argv[2]), "probe", {"url": sys.argv[3]})[1])' "$root/scripts" "$a" "$address")"
    [[ "$said" == net::ERR_* ]] || fail "the browser and $address: $said"
done
echo "ok: walls"

# --- Pictures in the right size.
"$a/qa" goto /anmelden > /dev/null
shot_a="$("$a/qa" shot)"
shot_b="$("$b/qa" shot)"
[ "$(size_of "$shot_a")" = "$DESKTOP_SIZE" ] || fail "desktop picture: $(size_of "$shot_a")"
[ "$(size_of "$shot_b")" = "$MOBILE_SIZE" ] || fail "mobile picture: $(size_of "$shot_b")"
echo "ok: pictures"

# --- Click and text arrive: the password typed into the field, the button clicked.
box="$("$a/qa" find --role button Anmelden | head -1)"
[[ "$box" =~ \[([0-9]+),([0-9]+)\ ([0-9]+)x([0-9]+)\] ]] || fail "no sign-in button: $box"
x=$((BASH_REMATCH[1] + BASH_REMATCH[3] / 2))
y=$((BASH_REMATCH[2] + BASH_REMATCH[4] / 2))
"$a/qa" type "$password" > /dev/null
"$a/qa" click "$x" "$y" > /dev/null
"$a/qa" find --role heading Regal | grep -q . || fail "not signed in"
"$a/qa" goto /eingang > /dev/null
"$a/qa" tree | grep -q "Noor Abendroth - Slow Light" || fail "the inbox does not list the clear album"
"$a/qa" layout > /dev/null || fail "layout faults on the inbox page: $("$a/qa" layout)"
echo "ok: click and text"

# --- A fresh session has no password; the demo's command line sets one. Taps arrive.
"$b/qa" tree | grep -qi 'password' || fail "no word of the password on the fresh sign-in page"
! "$b/qa" find --role textbox --contains pass | grep -q . || fail "a fresh session asks for a password"
printf '%s\n%s\n' "$password" "$password" \
    | nsenter --preserve-credentials -U -t "$(pgrep -f "^$b/demo/bin/kontor serve")" "$b/demo/kontor" password > /dev/null
"$b/qa" goto /anmelden > /dev/null
"$b/qa" type "$password" > /dev/null
"$b/qa" press --role button "Sign in" > /dev/null
"$b/qa" find --role button "Sign out" | grep -q . || fail "not signed in after a tap"
echo "ok: fresh session, tap"

# --- The tool stays in its session.
! "$a/qa" goto https://example.com > /dev/null 2>&1 || fail "goto took an address"
! "$a/qa" goto //example.com > /dev/null 2>&1 || fail "goto took a host"
! "$a/qa" upload /etc/hostname > /dev/null 2>&1 || fail "upload took a file outside the work folder"
grep -q "	click	$x $y	shot=001$" "$a/actions.log" || fail "actions.log lacks the click"
grep -q "	goto	.*FAILED$" "$a/actions.log" || fail "actions.log lacks the failure"
! "$session" start "$a" > /dev/null 2>&1 || fail "a second start in a running session's folder"
echo "ok: limits and actions.log"

# --- Stop leaves nothing.
left=()
for s in "$a" "$b"; do
    left+=($(tree_of "$(cut -d' ' -f1 "$s/qa.pid")"))
done
[ "${#left[@]}" -gt 6 ] || fail "the processes of the sessions were not found"
"$a/qa" stop
"$session" stop "$b"
sleep 1
for pid in "${left[@]}"; do
    [ ! -e "/proc/$pid" ] || [ "$(awk '{print $3}' "/proc/$pid/stat")" = Z ] \
        || fail "process $pid still runs: $(tr '\0' ' ' < "/proc/$pid/cmdline")"
done
! pgrep -af "$work" || fail "processes left"
[ -f "$shot_a" ] && [ -f "$a/actions.log" ] || fail "pictures or log gone after stop"
! "$a/qa" shot > /dev/null 2>&1 || fail "a picture after stop"
sessions=()
echo "ok: stopped, nothing left"
echo "qa-session.test: ok"
