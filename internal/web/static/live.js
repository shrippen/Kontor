// Pages that renew themselves (A-06): asking every few seconds, shared by the
// inbox, the downloads and the pages that wait for a search.
(function () {
  const WAIT_MS = 2000, RETRY_MAX_MS = 30000;
  const ANSWER_MS = 20000; // an asking nobody answers would stop all the others
  const TOLD_AFTER = 3; // failures in a row before the page says so
  const UNAUTHORIZED = 401, NOT_FOUND = 404;
  const SIGNED_OUT = new Error("signed out");
  const GONE = new Error("gone");

  // get asks url. A redirect leads to the sign-in: that is no outage.
  async function get(url) {
    const res = await fetch(url, { cache: "no-store", redirect: "manual", signal: AbortSignal.timeout(ANSWER_MS) });
    if (res.type === "opaqueredirect" || res.status === UNAUTHORIZED) throw SIGNED_OUT;
    if (res.status === NOT_FOUND) throw GONE;
    if (!res.ok) throw new Error(res.status);
    return res;
  }

  // note shows or hides what a page says of the server (live-notes).
  function note(name, shown) {
    const el = document.querySelector(`#view [data-live-${name}]`);
    if (el) el.hidden = !shown;
  }

  // pause is how long to wait for the next asking: after failures ever longer,
  // none where one was asked for meanwhile.
  function pause(failed, again, every) {
    if (failed) return Math.min(WAIT_MS * 2 ** (failed - 1), RETRY_MAX_MS);
    return again ? 0 : every();
  }

  // Asks url (or what url() says) every every() milliseconds while view is on the page, and hands
  // see what read makes of the answer; see returns false to stop. Nothing is
  // asked in a hidden tab; back in it, at once. A server that does not answer
  // is asked on, ever more seldom: after 2, 4, 8 ... 30 s. A sign-out ends it,
  // as does an address that is no more, where gone says what then.
  function poll({ view, url, read = (res) => res.json(), every = () => WAIT_MS, see, gone }) {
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
      if (view.isConnected) {
        note("out", over && failed > 0);
        note("lost", !over && failed >= TOLD_AFTER);
      }
      if (!over) timer = setTimeout(look, pause(failed, again, every));
    }

    document.addEventListener("visibilitychange", look, { signal: window.pageSignal });
    timer = setTimeout(look, every());
    return look; // asks at once
  }

  window.kontorLive = { get, poll };
})();

// Whether something below root was typed, chosen or ticked.
window.kontorLive.dirty = (root) =>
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
