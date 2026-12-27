"""Chromium's DevTools protocol over its pipe (--remote-debugging-pipe): no port, no
library. Messages are JSON, each ended by a zero byte."""
import itertools
import json
import os
import subprocess
import threading
import time

CALL_TIMEOUT_S = 30
POLL_S = 0.05


class CdpError(Exception):
    pass


class Browser:
    """A Chromium started with the pipe on its descriptors 3 and 4."""

    def __init__(self, command, on_event, log):
        to_read, to_write = os.pipe()
        from_read, from_write = os.pipe()

        def wire():
            # Via high numbers, so neither end is overwritten before it is moved.
            high = os.dup(to_read), os.dup(from_write)
            os.dup2(high[0], 3)
            os.dup2(high[1], 4)

        self.process = subprocess.Popen(command, preexec_fn=wire, close_fds=False, stdout=log, stderr=log)
        os.close(to_read)
        os.close(from_write)
        self._out, self._in = to_write, from_read
        self._on_event = on_event
        self._ids = itertools.count(1)
        self._answers = {}
        self._writing = threading.Lock()
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        rest = b""
        while chunk := os.read(self._in, 1 << 20):
            *messages, rest = (rest + chunk).split(b"\0")
            for message in messages:
                found = json.loads(message)
                if "id" in found:
                    self._answers[found["id"]] = found
                    continue
                self._on_event(found.get("sessionId"), found["method"], found.get("params", {}))

    def send(self, method, params=None, session=None):
        number = next(self._ids)
        message = {"id": number, "method": method, "params": params or {}}
        if session:
            message["sessionId"] = session
        data = json.dumps(message).encode() + b"\0"
        with self._writing:
            while data:
                data = data[os.write(self._out, data):]
        return number

    def call(self, method, params=None, session=None, gives_up=lambda: False):
        """Sends and waits for the answer; `gives_up` ends the wait early with {}: a
        dialog holds back the answer to the click that opened it."""
        number = self.send(method, params, session)
        deadline = time.monotonic() + CALL_TIMEOUT_S
        while number not in self._answers:
            if gives_up():
                return {}
            if self.process.poll() is not None:
                raise CdpError("the browser ended")
            if time.monotonic() > deadline:
                raise CdpError(f"{method}: no answer")
            time.sleep(POLL_S / 5)

        answer = self._answers.pop(number)
        if "error" in answer:
            raise CdpError(f"{method}: {answer['error'].get('message')}")
        return answer.get("result", {})
