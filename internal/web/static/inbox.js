// The list of the inbox renews itself in place (A-06, E-06): when the stamp of
// /eingang/stand differs, the page is fetched and its parts are swapped. Open
// folders, the place on the page and the focus stay; what was typed or ticked
// is not taken away, a link offers to renew then. A line says what got done.
// A row that was asked for something stays in its place (held.js).
(function () {
  const view = document.querySelector("[data-inbox]");
  if (!view) return;
  const BUSY_MS = 2000, IDLE_MS = 10000;
  const UPLOADED_MS = 5 * 60 * 1000; // a new folder is listed only once it is quiet
  const stale = view.querySelector("[data-inbox-stale]");
  const uploaded = new URL(location.href).searchParams.get("hochgeladen") === "done" ? Date.now() : 0;
  const said = window.kontorSaid.watch(view);
  let pending = null; // the page seen last, while it may not replace the list
  const held = window.kontorHeld.watch(view, { asked: () => (pending = null), sent: () => look() });

  // The numbers of the menu, above and in the bar, go with the list. Only
  // what a link says is swapped: an open "more" and the focus stay.
  const menu = (page) => page.querySelectorAll(".nav-links a, .bottom-nav a");
  function renumber(page) {
    const fresh = menu(page);
    menu(document).forEach((link, i) => link.replaceChildren(...fresh[i].cloneNode(true).childNodes));
  }

  // see fetches the page once per stamp and puts it in when nothing is lost.
  async function see(state) {
    let fetched = false;
    if (state.stamp === view.dataset.inbox) {
      pending = null;
    } else if (state.stamp !== pending?.dataset.inbox) {
      const asked = held.query();
      const res = await window.kontorLive.get(location.pathname + asked);
      const next = new DOMParser().parseFromString(await res.text(), "text/html").querySelector("[data-inbox]");
      if (!next || !view.isConnected) throw new Error("no list");
      // A row was held meanwhile: this page would move it.
      if (asked !== held.query()) return;
      said.tell(next);
      pending = next;
      fetched = true;
    }

    const edited = pending !== null && window.kontorInPlace.edited(view);
    stale.hidden = !edited;
    if (!pending) return;
    if (edited) {
      // The held rows show how far they are, all the same.
      if (fetched) held.renew(pending);
      return;
    }
    window.kontorInPlace.apply(view, pending);
    renumber(pending.ownerDocument);
    pending = null;
  }

  const look = window.kontorLive.poll({
    view,
    url: () => "/eingang/stand" + held.query(),
    every: () => (said.busy() || Date.now() - uploaded < UPLOADED_MS ? BUSY_MS : IDLE_MS),
    see,
  });
})();
