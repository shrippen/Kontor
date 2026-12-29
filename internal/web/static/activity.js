// The sign in the header says what Kontor does (A-06). It is asked for often
// while something is at work, seldom else, so that it comes on by itself, and
// never in a hidden tab (live.js). The strip of a scan asks /stand already;
// its answers move the sign too, and it asks by itself only when none does.
(function () {
  const BUSY_MS = 5000, LIST_MS = 2000, IDLE_MS = 10000, QUIET_MS = 60000;
  const sign = document.querySelector("[data-activity-sign]");
  const list = document.querySelector("[data-activity-list]");
  if (!sign) return;

  const busy = (at) => at.running + at.waiting > 0;

  function show(at) {
    const pill = sign.querySelector(".pill");
    sign.setAttribute("aria-label", at.label);
    sign.title = at.label;
    pill.dataset.state = busy(at) ? "run" : "off";
    pill.textContent = busy(at) ? at.running + at.waiting : "";
  }

  // On the page itself the list and the sign come with the page fetched anew.
  if (list) {
    async function see(text) {
      const next = new DOMParser().parseFromString(text, "text/html");
      const fresh = next.querySelector("[data-activity-list]");
      if (!fresh) throw new Error("no list");
      const said = next.querySelector("[data-activity-sign]");
      sign.setAttribute("aria-label", said.getAttribute("aria-label"));
      sign.title = said.title;
      sign.replaceChildren(...said.childNodes);
      const focused = list.contains(document.activeElement) && document.activeElement.getAttribute("href");
      if (list.innerHTML === fresh.innerHTML) return;
      list.replaceChildren(...fresh.childNodes);
      if (focused) [...list.querySelectorAll("a")].find((a) => a.getAttribute("href") === focused)?.focus();
    }
    window.kontorLive.poll({
      view: list,
      url: location.pathname,
      read: (res) => res.text(),
      every: () => (list.querySelector("tr") ? LIST_MS : IDLE_MS),
      see,
    });
    return;
  }

  const lit = () => sign.querySelector(".pill").dataset.state === "run";
  let asking = false;
  function follow() {
    if (asking) return;
    asking = true;
    window.kontorLive.poll({
      view: sign,
      url: "/stand",
      every: () => (lit() ? BUSY_MS : QUIET_MS),
      see: (state) => show(state.activity),
    });
  }

  addEventListener("kontor:stand", (event) => show(event.detail.activity), { signal: window.pageSignal });
  // The strip asks no more: its scan is over, or the server was not heard.
  addEventListener("kontor:stopped", follow, { signal: window.pageSignal });
  if (!document.querySelector(".scan-strip[data-scan]")) follow();
})();
