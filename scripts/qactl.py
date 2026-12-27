#!/usr/bin/env python3
"""Drives Kontor in a QA session (scripts/qa-session.sh), by picture and coordinates or by
the accessibility tree. It only talks to the session's socket.

    scripts/qa-session.sh start WORKDIR    then: WORKDIR/qa <command>   (WORKDIR/qa stop)

    qa shot                        picture of the page, numbered in the work folder
    qa click X Y [--button N] [--double]      (mobile: a tap)
    qa drag X1 Y1 X2 Y2            (mobile: a swipe)
    qa scroll X Y DX DY            the wheel at X Y; DY > 0 goes down
    qa key COMBO                   e.g. Return, Tab, shift+Tab, ctrl+a, Escape
    qa type TEXT                   into the field that has the focus
    qa hover X Y
    qa back                        the page before
    qa goto PATH                   a path of the session, e.g. /eingang
    qa upload FILE...              answers an open file chooser; files of the work folder only
    qa tree                        what a screen reader sees: role 'name' [x,y wxh]
    qa find [--role R] [--contains] NAME
    qa press [--role R] [--contains] NAME     clicks the first that matches
    qa text [--role R] [--contains] NAME
    qa layout                      cut off, overlapping, nameless; exit 1 if any

Coordinates are picture pixels. actions.log in the work folder: time, command,
arguments, last picture number, FAILED if it did not work.
"""
import argparse
import json
import os
import re
import shlex
import socket
import sys
from datetime import datetime
from pathlib import Path

SOCKET = "qa.sock"
ACTIONS_LOG = "actions.log"
SHOT_PATTERN = re.compile(r"shot-(\d+)\.png$")
# What only reads is not an action: not logged.
READ_ONLY = {"tree", "find", "text", "layout"}


def ask(work, command, args):
    """One request to the session in `work`; (ok, text)."""
    here = os.getcwd()
    os.chdir(work)  # a socket's path may hold only about 100 bytes
    try:
        with socket.socket(socket.AF_UNIX) as client:
            client.connect(SOCKET)
            stream = client.makefile("rw", encoding="utf-8")
            stream.write(json.dumps({"cmd": command, "args": args}) + "\n")
            stream.flush()
            reply = json.loads(stream.readline())
    except (OSError, json.JSONDecodeError):
        sys.exit(f"qactl: no session runs in {work} (stopped? scripts/qa-session.sh start)")
    finally:
        os.chdir(here)
    return reply["ok"], reply["out"]


def log_action(work, argv, command, ok):
    numbers = [int(m.group(1)) for p in work.iterdir() if (m := SHOT_PATTERN.match(p.name))]
    typed = shlex.join(argv[argv.index(command) + 1:])
    stamp = datetime.now().isoformat(timespec="seconds")
    fields = [stamp, command, typed, f"shot={max(numbers, default=0):03d}"]
    with open(work / ACTIONS_LOG, "a") as log:
        log.write("\t".join(fields + ([] if ok else ["FAILED"])) + "\n")


def parser():
    p = argparse.ArgumentParser(prog="qa", description=__doc__.split("\n\n")[0])
    p.add_argument("--work", type=Path, default=os.environ.get("QA_WORK"), help="the session's folder")
    sub = p.add_subparsers(dest="command", required=True)
    for name in ("shot", "back", "tree", "layout"):
        sub.add_parser(name)
    for name, fields in (("click", ("x", "y")), ("drag", ("x1", "y1", "x2", "y2")),
                         ("scroll", ("x", "y", "dx", "dy")), ("hover", ("x", "y"))):
        q = sub.add_parser(name)
        for field in fields:
            q.add_argument(field, type=int)
    sub.choices["click"].add_argument("--button", type=int, choices=(1, 2, 3), default=1)
    sub.choices["click"].add_argument("--double", action="store_true")
    sub.add_parser("key").add_argument("combo")
    sub.add_parser("type").add_argument("text")
    sub.add_parser("goto").add_argument("path")
    sub.add_parser("upload").add_argument("files", nargs="+")
    for name in ("find", "press", "text"):
        q = sub.add_parser(name)
        q.add_argument("--role")
        q.add_argument("--contains", action="store_true", help="name only has to contain NAME; case never counts")
        q.add_argument("name")
    return p


def main():
    args = vars(parser().parse_args())
    command, work = args.pop("command"), args.pop("work")
    if not work:
        sys.exit("qactl: no session; use WORKDIR/qa or --work WORKDIR")
    work = work.resolve()
    if command == "upload":
        args["files"] = [str(Path(f).resolve()) for f in args["files"]]

    ok, out = ask(work, command, args)
    if command not in READ_ONLY:
        log_action(work, sys.argv[1:], command, ok)
    if out:
        print(out if ok else f"qactl: {out}", file=sys.stdout if ok else sys.stderr)
    if not ok or (command == "layout" and out):
        sys.exit(1)


if __name__ == "__main__":
    main()
