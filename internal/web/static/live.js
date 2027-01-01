// What scripts ask and send by themselves, and pages that renew themselves
// (A-06): asking every few seconds, shared by the inbox, the downloads, the
// pages that wait for a search and the progress of a run.
(function () {
  const ANSWER_MS = 20000; // an asking nobody answers would stop all the others
  const UNAUTHORIZED = 401, NOT_FOUND = 404;
  const SIGN_IN = "/anmelden";
  const SIGNED_OUT = new Error("signed out");
  const GONE = new Error("gone");

  // ask fetches url, given up after wait ms or by cancel.
  function ask(url, init, cancel, wait = ANSWER_MS) {
    const limit = AbortSignal.timeout(wait);
    const signal = cancel ? AbortSignal.any([cancel, limit]) : limit;
    return fetch(url, { cache: "no-store", ...init, signal });
  }

  // get asks url. A redirect leads to the sign-in: that is no outage.
  async function get(url, cancel, wait) {
    const res = await ask(url, { redirect: "manual" }, cancel, wait);
    if (res.type === "opaqueredirect" || res.status === UNAUTHORIZED) throw SIGNED_OUT;
    if (res.status === NOT_FOUND) throw GONE;
    if (!res.ok) throw new Error(res.status);
    return res;
  }

  // post sends body to url, once: what got no answer may have been done, so it
  // is never sent again here. Redirects are followed and every answer is the
  // caller's, a refusing one too; only a sign-out is thrown.
  async function post(url, body, { cancel, keepalive } = {}) {
    const res = await ask(url, { method: "POST", body, keepalive }, cancel);
    const led = res.redirected && new URL(res.url).pathname === SIGN_IN;
    if (led || res.status === UNAUTHORIZED) throw SIGNED_OUT;
    return res;
  }

  window.kontorLive = { get, post, SIGN_IN, SIGNED_OUT, GONE, ANSWER_MS };
})();

(function () {
  const WAIT_MS = 2000, RETRY_MAX_MS = 30000;
  const TOLD_AFTER = 3; // failures in a row before the page says so
  const { get, SIGNED_OUT, GONE } = window.kontorLive;

  // note says in the page what is wrong with the server (live-notes): "lost",
  // "out", or "" for nothing.
  function note(trouble) {
    for (const name of ["lost", "out"]) {
      const el = document.querySelector(`#view [data-live-${name}]`);
      if (el) el.hidden = name !== trouble;
    }
  }

  // troubleOf is what to say of the server, by the askings failed in a row.
  function troubleOf(over, failed) {
    if (over) return failed > 0 ? "out" : "";
    return failed >= TOLD_AFTER ? "lost" : "";
  }

  // backoff is how long to wait after failures in a row: 2, 4, 8 ... 30 s.
  const backoff = (failed) => Math.min(WAIT_MS * 2 ** (failed - 1), RETRY_MAX_MS);

  // pause is how long to wait for the next asking: after failures ever longer,
  // none where one was asked for meanwhile.
  function pause(failed, again, every) {
    if (failed) return backoff(failed);
    return again ? 0 : every();
  }

  // Asks url (or what url() says) every every() milliseconds while view is on the page, and hands
  // see what read makes of the answer; see returns false to stop. Nothing is
  // asked in a hidden tab; back in it, at once. A server that does not answer
  // is asked on, ever more seldom: after 2, 4, 8 ... 30 s. A sign-out ends it,
  // as does an address that is no more, where gone says what then. tell says
  // what is wrong, where not the live-notes do.
  function poll({ view, url, read = (res) => res.json(), every = () => WAIT_MS, see, gone, tell = note }) {
    let timer, busy = false, again = false, over = false, failed = 0;

    // missed notes an asking without an answer, and whether to ask on.
    function missed(e) {
      const left = e === GONE && gone && view.isConnected;
      if (left) gone();
      over = left || e === SIGNED_OUT || !view.isConnected;
      failed = left ? 0 : failed + 1;
    }

    async function look() {
      clearTimeout(timer);
      // Asked for while one is under way: once more right after it.
      again = busy;
      if (over || busy || document.hidden || !view.isConnected) return;
      busy = true;
      try {
        const state = await read(await get(typeof url === "function" ? url() : url));
        over = !view.isConnected || (await see(state)) === false;
        failed = 0;
      } catch (e) {
        missed(e);
      }
      busy = false;
      if (view.isConnected) tell(troubleOf(over, failed));
      if (!over) timer = setTimeout(look, pause(failed, again, every));
    }

    document.addEventListener("visibilitychange", look, { signal: window.pageSignal });
    timer = setTimeout(look, every());
    return look; // asks at once
  }

  window.kontorLive.poll = poll;
  window.kontorLive.backoff = backoff; // for the search while typing (typing.js)
})();

// Whether something below root was typed, chosen or ticked, or is on its way
// into a field (data-unsaved).
window.kontorLive.dirty = (root) =>
  root.querySelector("[data-unsaved]") !== null ||
  [...root.querySelectorAll("input, textarea, select")].some((el) => {
    if (el.type === "hidden") return false;
    if (el.type === "checkbox" || el.type === "radio") return el.checked !== el.defaultChecked;
    if (el.type === "file") return el.files.length > 0;
    if (el.tagName === "SELECT") {
      const first = Math.max(0, [...el.options].findIndex((o) => o.defaultSelected));
      return el.selectedIndex !== first;
    }
    return el.value !== el.defaultValue;
  });
