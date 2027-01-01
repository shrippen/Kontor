#!/usr/bin/env python3
"""Runs Kontor from source with invented data: see demo/start.sh.

    run.py [de|en] --dir ORDNER --port N [--fresh] [--prepare | --no-build]

Everything lies under ORDNER. Kontor and the programs it starts get an environment of
their own (no keys, HOME in ORDNER) and reach no service but demo/net.py.
"""
import argparse
import ctypes
import os
import shlex
import shutil
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path

import yaml

import build
import net

HERE = Path(__file__).resolve().parent
REPO = HERE.parent
PR_SET_PDEATHSIG = 1
# Lies in a folder this script made: only such a one is cleared.
MARKER = ".kontor-demo"
MADE = ("config", "library", "inbox", "trash", "trash-books", "audiobooks", "upload", "covers", "certs")
ANSWER_WAIT_S = 30
# Kontor looks at the inbox when it starts, and then only after a write: a folder
# written within quiet_for of the start would wait ten minutes.
SETTLE_MARGIN_S = 1
# The first searches are over once the fake services were not asked for this long.
ASKED_QUIET_S = 5
ASKED_WAIT_S = 90
STOP_WAIT_S = 10


def compile_kontor(root):
    subprocess.run(["go", "build", "-o", str(root / "bin/kontor"), "./cmd/kontor"], cwd=REPO, check=True)


def write_config(root, port):
    """demo/kontor.yaml with the folders and port, and the music's paths of the example."""
    settings = yaml.safe_load((HERE / "kontor.yaml").read_text().replace("{dir}", str(root))
                              .replace("{port}", str(port)))
    settings["paths"] = yaml.safe_load((REPO / "kontor.example.yaml").read_text())["paths"]
    (root / "config").mkdir(parents=True, exist_ok=True)
    (root / "config/kontor.yaml").write_text(yaml.safe_dump(settings, sort_keys=False, allow_unicode=True))


def prepare(root, port, lang):
    """Binary, files and settings; a folder that has them is made anew."""
    if any(root.iterdir()) and not (root / MARKER).exists():
        sys.exit(f"demo: {root} is not empty and not a demo folder; its contents would be replaced")
    (root / MARKER).touch()
    for name in MADE:
        shutil.rmtree(root / name, ignore_errors=True)
    compile_kontor(root)
    password = build.build(root, lang)
    write_config(root, port)
    return password


def environment(root, proxy_port, authority):
    """All Kontor gets: nothing of the caller's but where programs are."""
    proxy = f"http://127.0.0.1:{proxy_port}"
    return {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": str(root / "home"), "LANG": "C.UTF-8",
            "TMPDIR": str(root / "home"), "KONTOR_CONFIG": str(root / "config"), "GOMAXPROCS": "8",
            "HTTP_PROXY": proxy, "HTTPS_PROXY": proxy, "SSL_CERT_FILE": str(authority),
            "SSL_CERT_DIR": str(root / "certs/none"),
            "KONTOR_TICKETMASTER_KEY": "demo",
            # Seals what is entered in the demo; worth nothing elsewhere.
            "KONTOR_SECRET_KEY": "demo-only-7Qm2xK9vL4tR8wZ1nB6cY3hF5jD0"}


def write_cli(root, env):
    """ORDNER/kontor: the command line of this demo, e.g. "ORDNER/kontor password"."""
    words = " ".join(f"{k}={shlex.quote(v)}" for k, v in env.items())
    script = root / "kontor"
    script.write_text(f'#!/bin/sh\nexec env -i {words} {shlex.quote(str(root / "bin/kontor"))} "$@"\n')
    script.chmod(0o755)


def cli(root, *args, **more):
    subprocess.run([str(root / "kontor"), *args], check=True, stdout=subprocess.DEVNULL, **more)


def die_with_parent():
    ctypes.CDLL(None).prctl(PR_SET_PDEATHSIG, signal.SIGKILL)


def answers(port):
    deadline = time.monotonic() + ANSWER_WAIT_S
    while time.monotonic() < deadline:
        with socket.socket() as probe:
            if probe.connect_ex(("127.0.0.1", port)) == 0:
                return True
        time.sleep(0.1)
    return False


def settle(root):
    """Waits until what was just made counts as quiet."""
    quiet = float(yaml.safe_load((root / "config/kontor.yaml").read_text())["quiet_for"].removesuffix("s"))
    newest = max(p.stat().st_ctime for p in (root / "inbox").rglob("*"))
    time.sleep(max(0.0, newest + quiet + SETTLE_MARGIN_S - time.time()))


def searched(root):
    """Waits until the searches of the inbox are over, so that the first look shows them."""
    log, began = root / "net.log", time.monotonic()
    while time.monotonic() - began < ASKED_WAIT_S:
        if log.is_file() and time.time() - log.stat().st_mtime > ASKED_QUIET_S:
            return
        time.sleep(1)


def stop_group(server):
    """Kontor and whatever it started, ffmpeg for one."""
    try:
        os.killpg(server.pid, signal.SIGTERM)
        server.wait(STOP_WAIT_S)
    except (ProcessLookupError, subprocess.TimeoutExpired):
        pass
    try:
        os.killpg(server.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def serve(root, port, password):
    proxy_port, authority = net.serve(root)
    env = environment(root, proxy_port, authority)
    write_cli(root, env)
    cli(root, "adopt", "audiobooks")
    cli(root, "scan")
    if password:
        cli(root, "password", input=f"{password}\n{password}\n".encode())

    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    settle(root)
    with open(root / "kontor.log", "w") as log:
        server = subprocess.Popen([str(root / "bin/kontor"), "serve"], env=env, stdout=log, stderr=log,
                                  cwd=root, start_new_session=True, preexec_fn=die_with_parent)
    try:
        if not answers(port):
            sys.exit(f"demo: Kontor does not answer, see {root}/kontor.log")
        searched(root)
        print(f"Kontor demo: http://127.0.0.1:{port}/")
        print(f"Password: {password}" if password else f"No password yet; set it with: {root}/kontor password",
              flush=True)
        sys.exit(server.wait())
    except KeyboardInterrupt:
        sys.exit(0)
    finally:
        stop_group(server)


def main():
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("lang", nargs="?", choices=("de", "en"), default="de")
    parser.add_argument("--dir", type=Path, required=True)
    parser.add_argument("--port", type=int, required=True)
    parser.add_argument("--fresh", action="store_true", help="no password set")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--prepare", action="store_true", help="only build the program and the files")
    mode.add_argument("--no-build", action="store_true", help="run what --prepare made")
    args = parser.parse_args()

    root = args.dir.resolve()
    root.mkdir(parents=True, exist_ok=True)
    password = build.load()[0]["demo_password"]
    if not args.no_build:
        prepare(root, args.port, args.lang)
    if args.prepare:
        return
    serve(root, args.port, "" if args.fresh else password)


if __name__ == "__main__":
    main()
