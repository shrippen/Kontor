// A page that waits for something (data-await) is shown anew once a wait is
// gone from it: folds stay open, the focus and the place on the page stay.
// Not over what was typed or ticked: then a button offers it.
(function () {
  const view = document.getElementById("view");
  const wait = view.querySelector("[data-await]");
  if (!wait || view.dataset.awaiting) return; // each wait brings this script
  view.dataset.awaiting = "1";
  const url = new URL(wait.dataset.url || location.href, location.href);

  const waits = (page) => [...page.querySelectorAll("#view [data-await]")].map((el) => el.dataset.await);

  window.kontorLive.poll({
    view,
    url: url.href,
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
      renew(html, !left.length);
      return false;
    },
  });

  function offer(over) {
    for (const el of view.querySelectorAll("[data-await]")) el.hidden = over.includes(el.dataset.await);
    const stale = view.querySelector("[data-await-stale]");
    stale.querySelector("a").href = url.href;
    stale.hidden = false;
  }

  async function renew(html, done) {
    const { rowOf, foldKey, nature, refocus } = window.kontorFocus;
    const y = scrollY;
    const at = document.activeElement;
    const focus = view.contains(at) && at !== view && { el: at, row: rowOf(at), nature: nature(at) };
    const folds = new Map([...view.querySelectorAll("details")].map((f) => [foldKey(f), f.open]));

    // Focus and place come with the new page: later, they would take what the
    // reader has chosen meanwhile.
    const place = (next) => {
      scrollTo(0, y);
      if (focus) refocus(next, focus);
      if (!done) return;
      const said = document.querySelector("[data-renewed]");
      said.textContent = said.dataset.done;
    };
    // Before the page is put in: a fold opened later takes no focus at once.
    const unfold = (page) => {
      for (const fold of page.querySelectorAll("#view details")) fold.toggleAttribute("open", folds.get(foldKey(fold)) ?? fold.open);
      return place;
    };
    if (!(await window.kontorShow(html, url, unfold))) location.reload();
  }
})();
