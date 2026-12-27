"""The session's tab: its setup (size, language, touch), what happens in it (dialogs,
file chooser, new tabs, requests) and input by picture coordinates."""
import base64
import enum
import time

SETTLE_QUIET_S = 0.4
SETTLE_MOST_S = 8.0
STEP_S = 0.03
DRAG_STEPS = 8
MOBILE_AGENT = ("Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) "
                "Chrome/{version} Mobile Safari/537.36")
BUTTONS = {1: ("left", 1), 2: ("middle", 4), 3: ("right", 2)}
MODIFIERS = {"alt": 1, "ctrl": 2, "meta": 4, "shift": 8}
# name: (key, code, key code, text)
KEYS = {
    "return": ("Enter", "Enter", 13, "\r"), "enter": ("Enter", "Enter", 13, "\r"),
    "tab": ("Tab", "Tab", 9, ""), "escape": ("Escape", "Escape", 27, ""),
    "backspace": ("Backspace", "Backspace", 8, ""), "delete": ("Delete", "Delete", 46, ""),
    "space": (" ", "Space", 32, " "), "home": ("Home", "Home", 36, ""), "end": ("End", "End", 35, ""),
    "pageup": ("PageUp", "PageUp", 33, ""), "pagedown": ("PageDown", "PageDown", 34, ""),
    "left": ("ArrowLeft", "ArrowLeft", 37, ""), "up": ("ArrowUp", "ArrowUp", 38, ""),
    "right": ("ArrowRight", "ArrowRight", 39, ""), "down": ("ArrowDown", "ArrowDown", 40, ""),
}


class Device(enum.Enum):
    DESKTOP = (1280, 800)
    MOBILE = (390, 844)


class Page:
    def __init__(self, browser_, device, language):
        self.browser = browser_
        self.device = device
        self.language = language
        self.session = None
        self.tabs = []  # (target id, session), the current one last
        self.fresh = []  # tabs not yet set up
        self.dialog = None
        self.chooser = None
        self.requests = set()
        self.moved = 0.0

    # ---- events (called by the reading thread: only remember) ----

    def event(self, session, method, params):
        if method == "Target.targetCreated" and params["targetInfo"]["type"] == "page":
            self.fresh.append(params["targetInfo"]["targetId"])
        elif method == "Target.targetDestroyed":
            self.tabs = [t for t in self.tabs if t[0] != params["targetId"]]
        elif session != self.session:
            return
        elif method == "Page.javascriptDialogOpening":
            self.dialog = params
        elif method == "Page.javascriptDialogClosed":
            self.dialog = None
        elif method == "Page.fileChooserOpened":
            self.chooser = params
        elif method == "Network.requestWillBeSent":
            self.requests.add(params["requestId"])
            self.moved = time.monotonic()
        elif method in ("Network.loadingFinished", "Network.loadingFailed"):
            self.requests.discard(params["requestId"])
            self.moved = time.monotonic()

    # ---- tabs ----

    def call(self, method, params=None):
        return self.browser.call(method, params, self.session, gives_up=lambda: self.dialog is not None)

    def attach_new(self):
        """A new tab becomes the current one, so that it cannot hang the session."""
        while self.fresh:
            target = self.fresh.pop(0)
            if any(t[0] == target for t in self.tabs):
                continue
            found = self.browser.call("Target.attachToTarget", {"targetId": target, "flatten": True})
            self.session, self.dialog, self.chooser = found["sessionId"], None, None
            self.tabs.append((target, self.session))
            self.requests.clear()
            self.set_up()
        if self.tabs:
            self.session = self.tabs[-1][1]

    def set_up(self):
        for domain in ("Page", "Network", "DOM", "Accessibility", "Runtime"):
            self.call(f"{domain}.enable")
        self.call("Page.setInterceptFileChooserDialog", {"enabled": True})
        self.call("Emulation.setFocusEmulationEnabled", {"enabled": True})

        mobile = self.device is Device.MOBILE
        width, height = self.device.value
        version = self.browser.call("Browser.getVersion")
        agent = MOBILE_AGENT.format(version=version["product"].split("/")[1]) if mobile else \
            version["userAgent"].replace("HeadlessChrome", "Chrome")
        self.call("Network.setUserAgentOverride", {"userAgent": agent, "acceptLanguage": self.language})
        self.call("Emulation.setDeviceMetricsOverride",
                  {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
        if mobile:
            self.call("Emulation.setTouchEmulationEnabled", {"enabled": True, "maxTouchPoints": 5})

    def settle(self):
        """Waits until no request is open and none came for a moment."""
        deadline = time.monotonic() + SETTLE_MOST_S
        time.sleep(STEP_S * 3)
        while time.monotonic() < deadline and self.dialog is None:
            quiet = time.monotonic() - self.moved > SETTLE_QUIET_S
            if quiet and not self.requests and self.ready():
                break
            time.sleep(STEP_S)
        self.attach_new()

    def ready(self):
        try:
            found = self.call("Runtime.evaluate", {"expression": "document.readyState"})
        except Exception:  # noqa: BLE001 (between two pages there is none)
            return False
        return found.get("result", {}).get("value") == "complete"

    # ---- input ----

    def mouse(self, kind, x, y, **more):
        self.call("Input.dispatchMouseEvent", {"type": kind, "x": x, "y": y, **more})

    def touch(self, kind, *points):
        self.call("Input.dispatchTouchEvent", {"type": kind, "touchPoints": [{"x": x, "y": y} for x, y in points]})

    def click(self, x, y, button=1, count=1):
        if self.device is Device.MOBILE and button == 1:
            for _ in range(count):
                self.touch("touchStart", (x, y))
                self.touch("touchEnd")
            return
        name, mask = BUTTONS[button]
        self.mouse("mouseMoved", x, y)
        for n in range(1, count + 1):
            self.mouse("mousePressed", x, y, button=name, buttons=mask, clickCount=n)
            self.mouse("mouseReleased", x, y, button=name, buttons=0, clickCount=n)

    def drag(self, x1, y1, x2, y2):
        points = [(x1 + (x2 - x1) * s // DRAG_STEPS, y1 + (y2 - y1) * s // DRAG_STEPS)
                  for s in range(1, DRAG_STEPS + 1)]
        if self.device is Device.MOBILE:
            self.touch("touchStart", (x1, y1))
            for point in points:
                self.touch("touchMove", point)
                time.sleep(STEP_S)
            self.touch("touchEnd")
            return
        self.mouse("mouseMoved", x1, y1)
        self.mouse("mousePressed", x1, y1, button="left", buttons=1, clickCount=1)
        for x, y in points:
            self.mouse("mouseMoved", x, y, button="left", buttons=1)
            time.sleep(STEP_S)
        self.mouse("mouseReleased", x2, y2, button="left", buttons=0, clickCount=1)

    def scroll(self, x, y, dx, dy):
        self.mouse("mouseWheel", x, y, deltaX=dx, deltaY=dy)

    def key(self, combo):
        *held, name = combo.split("+")
        unknown = [m for m in held if m.lower() not in MODIFIERS]
        if unknown or (name.lower() not in KEYS and len(name) != 1):
            raise ValueError(f"unknown key: {combo}")
        modifiers = sum(MODIFIERS[m.lower()] for m in held)
        key, code, number, text = KEYS.get(name.lower()) or (name, f"Key{name.upper()}", ord(name.upper()), name)
        common = {"modifiers": modifiers, "key": key, "code": code, "windowsVirtualKeyCode": number}
        typed = {"text": text, "unmodifiedText": text} if text and modifiers in (0, MODIFIERS["shift"]) else {}
        if modifiers == MODIFIERS["ctrl"] and name.lower() == "a":
            typed = {"commands": ["selectAll"]}
        self.call("Input.dispatchKeyEvent", {"type": "keyDown" if typed else "rawKeyDown", **common, **typed})
        self.call("Input.dispatchKeyEvent", {"type": "keyUp", **common})

    def picture(self):
        found = self.call("Page.captureScreenshot", {"format": "png"})
        return base64.b64decode(found["data"])
