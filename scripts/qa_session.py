#!/usr/bin/env python3
"""Starts and stops a QA session: see scripts/qa-session.sh.

    build and files (outside) ─► bwrap: own network, own processes, no home, no /mnt
                                  └─ qadaemon.py: demo (Kontor, fake services) + Chromium
"""
import argparse
import os
import shlex
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

import qactl

REPO = Path(__file__).resolve().parents[1]
PID_FILE = "qa.pid"
PROFILE_MARK = ".kontor-qa"  # only a browser profile with it is cleared
READY = "session.ready"
PORT = 8080
START_WAIT_S = 300
STOP_WAIT_S = 15
POLL_S = 0.2
# Hidden in the session: the owner's files and the desktop's sockets.
HIDDEN = ("/tmp", "/var/tmp", "/run", "/home", "/root", "/mnt", "/media", "/srv")


def start_time(pid):
    """Field 22 of /proc/PID/stat, after the command name, which may hold spaces."""
    return Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[19]


def session_pid(work):
    """The running session's pid from qa.pid ("PID STARTTIME"), else None: a pid is
    never signalled on the file's word alone."""
    try:
        pid, started = (work / PID_FILE).read_text().split()
        if start_time(pid) == started:
            return int(pid)
    except (OSError, ValueError, IndexError):
        pass
    (work / PID_FILE).unlink(missing_ok=True)
    return None


def jail(work, options):
    command = ["bwrap", "--unshare-user", "--unshare-pid", "--unshare-net", "--unshare-ipc",
               "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"]
    for folder in HIDDEN:
        if Path(folder).is_dir():
            command += ["--tmpfs", folder]
    command += ["--ro-bind", str(REPO), str(REPO), "--bind", str(work), str(work), "--clearenv"]
    env = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": str(work / "demo/home"), "LANG": "C.UTF-8",
           "PYTHONDONTWRITEBYTECODE": "1", "GOMAXPROCS": "8"}
    if os.environ.get("QA_TEST"):
        env["QA_TEST"] = "1"
    for name, value in env.items():
        command += ["--setenv", name, value]
    return command + ["--chdir", str(work), "python3", str(REPO / "scripts/qadaemon.py"), str(work), *options]


def write_wrapper(work):
    wrapper = work / "qa"
    script, control, folder = (shlex.quote(str(p)) for p in
                               (REPO / "scripts/qa-session.sh", REPO / "scripts/qactl.py", work))
    wrapper.write_text(f"""#!/usr/bin/env bash
if [ "${{1:-}}" = stop ]; then
    exec {script} stop {folder}
fi
exec python3 -B {control} --work {folder} "$@"
""")
    wrapper.chmod(0o755)


def start(work, args):
    if session_pid(work):
        sys.exit(f"qa-session: a session already runs in {work} (stop it first)")
    if not shutil.which("bwrap") or not shutil.which("chromium"):
        sys.exit("qa-session: bwrap and chromium are needed")
    work.mkdir(parents=True, exist_ok=True)
    profile = work / "profile"
    if profile.exists() and not (profile / PROFILE_MARK).exists():
        sys.exit(f"qa-session: {profile} is not of a session; it would be replaced")

    prepare = [sys.executable, "-B", str(REPO / "demo/run.py"), args.language, "--dir", str(work / "demo"),
               "--port", str(PORT), "--prepare"]
    if subprocess.run(prepare).returncode:
        sys.exit(1)  # demo/run.py has said why
    for name in (READY, "qa.sock", "demo/net.log"):
        (work / name).unlink(missing_ok=True)
    shutil.rmtree(profile, ignore_errors=True)
    profile.mkdir()
    (profile / PROFILE_MARK).touch()
    write_wrapper(work)

    options = ["--language", args.language, *(["--mobile"] if args.mobile else []),
               *(["--fresh"] if args.fresh else [])]
    with open(work / "session.log", "w") as log:
        session = subprocess.Popen(jail(work, options), stdout=log, stderr=log, stdin=subprocess.DEVNULL,
                                   start_new_session=True)
    (work / PID_FILE).write_text(f"{session.pid} {start_time(session.pid)}\n")
    wait_ready(work, session)


def wait_ready(work, session):
    """Returns once the session answers; an interrupted or failed start leaves nothing."""
    deadline = time.monotonic() + START_WAIT_S
    try:
        while time.monotonic() < deadline and session.poll() is None:
            if (work / READY).exists():
                print(work)
                return
            time.sleep(POLL_S)
    except BaseException:
        kill(session.pid)
        raise
    kill(session.pid)
    sys.exit(f"qa-session: the session did not come up, see {work / 'session.log'}")


def kill(pid):
    """The group holds the first process of the session's pid namespace: with it goes all
    in there, so no --die-with-parent, which would end the session with `start`."""
    try:
        os.killpg(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass


def gone(pid):
    try:
        return Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[0] == "Z"
    except OSError:
        return True


def stop(work):
    pid = session_pid(work)
    if not pid:
        print(f"qa-session: no running session in {work}", file=sys.stderr)
        return
    try:
        qactl.ask(work, "stop", {})
    except SystemExit:
        os.killpg(pid, signal.SIGTERM)
    deadline = time.monotonic() + STOP_WAIT_S
    while not gone(pid) and time.monotonic() < deadline:
        time.sleep(POLL_S)
    if not gone(pid):
        kill(pid)
    for name in (PID_FILE, READY, "qa.sock"):
        (work / name).unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(prog="qa-session.sh", description=__doc__.split("\n\n")[0])
    parser.add_argument("command", choices=("start", "stop"))
    parser.add_argument("work", type=Path)
    parser.add_argument("--mobile", action="store_true", help="390x844, touch, mobile browser")
    parser.add_argument("--fresh", action="store_true", help="no password set")
    parser.add_argument("--language", choices=("de", "en"), default="de")
    args = parser.parse_args()

    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    if args.command == "stop":
        stop(args.work.resolve())
        return
    start(args.work.resolve(), args)


if __name__ == "__main__":
    main()
