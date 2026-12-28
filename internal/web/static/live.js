// Pages that renew themselves (A-06): asking every few seconds, shared by the
// inbox, the downloads and the pages that wait for a search.
(function () {
  const WAIT_MS = 2000;

  // Asks url every every() milliseconds while view is on the page, and hands
  // see what read makes of the answer; see returns false to stop. Nothing is
  // asked in a hidden tab; back in it, at once. A server that does not answer,
  // or a sign-out, ends the asking: lost is called.
  function poll({ view, url, read = (res) => res.json(), every = () => WAIT_MS, see, lost }) {
    let timer, busy = false, over = false;

    async function look() {
      clearTimeout(timer);
      if (over || busy || document.hidden || !view.isConnected) return;
      busy = true;
      try {
        const res = await fetch(url, { cache: "no-store", redirect: "error" });
        if (!res.ok) throw new Error(res.status);
        const state = await read(res);
        over = !view.isConnected || (await see(state)) === false;
      } catch (e) {
        over = true;
        if (view.isConnected) lost();
      }
      busy = false;
      if (!over) timer = setTimeout(look, every());
    }

    document.addEventListener("visibilitychange", look, { signal: window.pageSignal });
    timer = setTimeout(look, every());
  }

  // Whether something below root was typed, chosen or ticked.
  function dirty(root) {
    return [...root.querySelectorAll("input, textarea, select")].some((el) => {
      if (el.type === "hidden") return false;
      if (el.type === "checkbox" || el.type === "radio") return el.checked !== el.defaultChecked;
      if (el.type === "file") return el.files.length > 0;
      if (el.tagName === "SELECT") {
        const first = Math.max(0, [...el.options].findIndex((o) => o.defaultSelected));
        return el.selectedIndex !== first;
      }
      return el.value !== el.defaultValue;
    });
  }

  window.kontorLive = { poll, dirty };

  // A page that waits for a search (data-await) is shown anew once the wait is
  // gone from it, by its own link, which stays for who has no script. Not over
  // what was typed or ticked.
  const wait = document.querySelector("[data-await]");
  if (!wait) return;
  poll({
    view: wait,
    url: location.href,
    read: async (res) => new DOMParser().parseFromString(await res.text(), "text/html"),
    see: (next) => {
      if (next.querySelector("[data-await]") || dirty(document.getElementById("view"))) return true;
      wait.querySelector("a").click();
      return false;
    },
    lost: () => {},
  });
})();
