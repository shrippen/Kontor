// A page that waits for something (data-await) is shown anew once a wait is
// gone from it: folds stay open, the focus and the place on the page stay.
// Not over what was typed or ticked: then a button offers it.
(function () {
  const view = document.getElementById("view");
  const wait = view.querySelector("[data-await]");
  if (!wait || view.dataset.awaiting) return; // each wait brings this script
  view.dataset.awaiting = "1";
  // Asked each time: a search changes the address (typing.js).
  const address = () => new URL(wait.dataset.url || location.href, location.href);

  const waits = (page) => [...page.querySelectorAll("#view [data-await]")].map((el) => el.dataset.await);

  // Where to go once the page itself is no more: a book taken in or moved.
  const away = view.querySelector("[data-await-gone]");
  // A click the browser follows itself, with nothing playing, comes first.
  let leaving = false;
  addEventListener("beforeunload", () => { leaving = true; }, { signal: window.pageSignal });
  const leave = () => {
    if (!leaving && !view.hasAttribute("aria-busy") && !window.kontorLive.dirty(view)) away.click();
  };

  window.kontorLive.poll({
    view,
    url: () => address().href,
    gone: away && leave,
    read: (res) => res.text(),
    see: (html) => {
      const left = waits(new DOMParser().parseFromString(html, "text/html"));
      const over = waits(document).filter((one) => !left.includes(one));
      if (!over.length) return true;
      if (window.kontorLive.dirty(view)) {
        offer(over);
        return left.length > 0; // ask on for the others
      }
      if (view.hasAttribute("aria-busy")) return true; // another page is on its way
      window.kontorPage.replacePage(html, address());
      return false;
    },
  });

  // The page's own button offers it, else the link of the note.
  function offer(over) {
    for (const el of view.querySelectorAll("[data-await]")) el.hidden = over.includes(el.dataset.await);
    const stale = view.querySelector("[data-await-stale]");
    const link = stale.querySelector("a");
    if (link) link.href = address().href;
    stale.hidden = false;
  }
})();
