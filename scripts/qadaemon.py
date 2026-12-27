#!/usr/bin/env python3
"""The session itself, run by qa_session.py inside its jail (no network but its own
loopback): the demo, a headless Chromium, and a socket qactl.py talks to.

    qactl.py ──WORK/qa.sock──► qadaemon ──pipe──► Chromium ──127.0.0.1──► Kontor ──► demo/net.py
"""
import argparse
import json
import os
import re
import signal
import socket
import subprocess
import sys
from pathlib import Path

import qatree
from qacdp import Browser
from qapage import Device, Page

REPO = Path(__file__).resolve().parents[1]
PORT = 8080
BASE = f"http://127.0.0.1:{PORT}"
SOCKET = "qa.sock"
READY = "session.ready"
SHOT = "shot-{:03d}.png"
SHOT_PATTERN = re.compile(r"shot-(\d+)\.png$")
LANGUAGES = {"de": "de-DE,de", "en": "en-US,en"}
IDLE_S = 1.0


def chromium(work, device, language):
    width, height = device.value
    return ["chromium", "--headless=new", "--remote-debugging-pipe", f"--user-data-dir={work / 'profile'}",
            "--mute-audio", f"--window-size={width},{height}", "--force-device-scale-factor=1",
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", "--no-proxy-server", "--no-first-run",
            "--disable-background-networking", "--disable-component-update", "--disable-sync",
            "--disable-dev-shm-usage", f"--lang={language}", "about:blank"]


class Session:
    def __init__(self, work, args):
        self.work = work
        device = Device.MOBILE if args.mobile else Device.DESKTOP
        self.demo = self.start_demo(args)
        self.page = None
        log = open(work / "chromium.log", "w")
        browser = Browser(chromium(work, device, args.language), self.event, log)
        self.page = Page(browser, device, LANGUAGES[args.language])
        browser.call("Target.setDiscoverTargets", {"discover": True})
        self.page.attach_new()
        self.page.call("Page.navigate", {"url": BASE + "/"})
        self.page.settle()

    def event(self, session, method, params):
        if self.page:
            self.page.event(session, method, params)

    def start_demo(self, args):
        """demo/run.py on what was prepared; returns once it printed its password line."""
        command = [sys.executable, "-B", str(REPO / "demo/run.py"), args.language, "--dir", str(self.work / "demo"),
                   "--port", str(PORT), "--no-build", *(["--fresh"] if args.fresh else [])]
        demo = subprocess.Popen(command, stdout=subprocess.PIPE, text=True)
        for line in demo.stdout:
            print(line, end="", flush=True)
            if "password" in line.lower():
                return demo
        raise SystemExit("qadaemon: the demo did not start")

    # ---- commands ----

    def shot(self, _):
        if self.page.dialog:
            return self.dialog_note()
        numbers = [int(m.group(1)) for p in self.work.iterdir() if (m := SHOT_PATTERN.match(p.name))]
        path = self.work / SHOT.format(max(numbers, default=0) + 1)
        path.write_bytes(self.page.picture())
        return str(path)

    def dialog_note(self):
        found = self.page.dialog
        return (f"A {found['type']} dialog of the page is open: '{found['message']}'. "
                "key Return accepts it, key Escape dismisses it.")

    def click(self, a):
        self.page.click(a["x"], a["y"], a.get("button", 1), 2 if a.get("double") else 1)

    def drag(self, a):
        self.page.drag(a["x1"], a["y1"], a["x2"], a["y2"])

    def scroll(self, a):
        self.page.scroll(a["x"], a["y"], a["dx"], a["dy"])

    def hover(self, a):
        self.page.mouse("mouseMoved", a["x"], a["y"])

    def key(self, a):
        if self.page.dialog and a["combo"] in ("Return", "Escape"):
            self.page.call("Page.handleJavaScriptDialog", {"accept": a["combo"] == "Return"})
            self.page.dialog = None
            return None
        self.page.key(a["combo"])

    def type(self, a):
        self.page.call("Input.insertText", {"text": a["text"]})

    def back(self, _):
        history = self.page.call("Page.getNavigationHistory")
        index = history["currentIndex"]
        earlier = [e for e in history["entries"][:index] if e["url"] != "about:blank"]
        if earlier:
            self.page.call("Page.navigateToHistoryEntry", {"entryId": earlier[-1]["id"]})
            return None
        if len(self.page.tabs) < 2:
            raise ValueError("there is no page before this one")
        self.page.browser.call("Target.closeTarget", {"targetId": self.page.tabs.pop()[0]})

    def goto(self, a):
        path = a["path"]
        if not path.startswith("/") or path.startswith("//") or "\\" in path:
            raise ValueError("only paths of the session, such as /eingang")
        self.page.call("Page.navigate", {"url": BASE + path})

    def probe(self, a):
        """For qa-session.test.sh only: whether the browser itself can reach an address."""
        if not os.environ.get("QA_TEST"):
            raise ValueError("unknown command")
        return self.page.call("Page.navigate", {"url": a["url"]}).get("errorText", "reached")

    def upload(self, a):
        if not self.page.chooser:
            raise ValueError("no file chooser is open: click the file field first")
        files = [Path(f).resolve() for f in a["files"]]
        for path in files:
            if not path.is_relative_to(self.work) or not path.exists():
                raise ValueError(f"only files of the work folder: {path}")
        self.page.call("DOM.setFileInputFiles",
                       {"files": [str(f) for f in files], "backendNodeId": self.page.chooser["backendNodeId"]})
        self.page.chooser = None

    def tree(self, _):
        return qatree.tree(self.page)

    def layout(self, _):
        return qatree.layout(self.page)

    def matching(self, a):
        return qatree.find(self.page, a["name"], a.get("role"), a.get("contains"))

    def first(self, a):
        found = self.matching(a)
        if not found:
            raise ValueError(f"no element '{a['name']}'")
        return found[0]

    def find(self, a):
        return "\n".join(qatree.describe(self.page, n) for n in self.matching(a))

    def text(self, a):
        node = self.first(a)
        return node.value or node.name

    def press(self, a):
        node = self.first(a)
        self.page.call("DOM.scrollIntoViewIfNeeded", {"backendNodeId": node.backend})
        place = qatree.box(self.page, node)
        if not place:
            raise ValueError(f"'{a['name']}' cannot be seen")
        self.page.click(place[0] + place[2] // 2, place[1] + place[3] // 2)
        return f"pressed {qatree.describe(self.page, node)}"

    # ---- serving ----

    def run(self, name, args):
        """Carries out one command; after what changes the page, waits until it rests."""
        self.page.attach_new()
        if self.page.dialog and name not in ("shot", "key"):
            raise ValueError(self.dialog_note())
        out = getattr(self, name)(args)
        if name not in ("shot", "tree", "find", "text", "layout"):
            self.page.settle()
        if self.page.dialog and name != "shot":
            return self.dialog_note()
        if self.page.chooser and name in ("click", "press", "key"):
            return f"{out or ''}\nA file chooser is open: upload FILE answers it.".strip()
        return out or ""

    def answer(self, connection):
        """One request line, one answer line; returns False on "stop"."""
        with connection, connection.makefile("rw", encoding="utf-8") as stream:
            request = json.loads(stream.readline() or "{}")
            name = request.get("cmd", "")
            if name == "stop":
                stream.write(json.dumps({"ok": True, "out": "stopping"}) + "\n")
                return False
            try:
                reply = {"ok": True, "out": self.run(name, request.get("args", {}))}
            except Exception as error:  # noqa: BLE001 (the session goes on; the caller hears why)
                reply = {"ok": False, "out": str(error)}
            stream.write(json.dumps(reply) + "\n")
        return True

    def serve(self):
        # A relative name: the path of a socket may hold only about 100 bytes.
        os.chdir(self.work)
        with socket.socket(socket.AF_UNIX) as server:
            server.bind(SOCKET)
            server.listen()
            server.settimeout(IDLE_S)
            (self.work / READY).touch()
            while self.demo.poll() is None and self.page.browser.process.poll() is None:
                try:
                    connection = server.accept()[0]
                except TimeoutError:
                    continue
                connection.settimeout(None)
                if not self.answer(connection):
                    return

    def close(self):
        self.page.browser.process.terminate()
        self.demo.terminate()
        self.demo.wait()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("work", type=Path)
    parser.add_argument("--language", choices=tuple(LANGUAGES), default="de")
    parser.add_argument("--mobile", action="store_true")
    parser.add_argument("--fresh", action="store_true")
    args = parser.parse_args()

    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    session = Session(args.work.resolve(), args)
    try:
        session.serve()
    finally:
        session.close()


if __name__ == "__main__":
    main()
