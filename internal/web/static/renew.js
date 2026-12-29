// Shows a page that renews itself in place of this one (await.js, kontor.js):
// folds stay open, the focus and the place on the page stay, and what came new
// (data-news) is brought into view, as after a button (book.js).
(function () {
  const news = () => [...document.querySelectorAll("#view [data-news]")];
  const text = (el) => el.textContent.replace(/\s+/g, " ").trim();

  const seen = () => news().map(text);
  const showNew = (before) => news().find((el) => !before.includes(text(el)))?.scrollIntoView({ block: "nearest" });

  // renew shows the page html fetched from url.
  async function renew(html, url) {
    const { rowOf, foldKey, nature, refocus } = window.kontorFocus;
    const view = document.getElementById("view");
    const y = scrollY;
    const before = seen();
    const at = document.activeElement;
    const focus = view.contains(at) && at !== view && { el: at, row: rowOf(at), nature: nature(at) };
    const folds = new Map([...view.querySelectorAll("details")].map((f) => [foldKey(f), f.open]));

    // Focus and place come with the new page: later, they would take what the
    // reader has chosen meanwhile.
    const place = (next) => {
      scrollTo(0, y);
      if (focus) {
        next.dataset.restoring = ""; // bar.js scrolls to what gets the focus
        refocus(next, focus);
        delete next.dataset.restoring;
      }
      showNew(before);

      if (next.querySelector("[data-await], [data-scan]")) return;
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

  // What a page says once, by its address.
  const ONCE = ["grund", "haken", "neu", "fehler", "gleich", "neuer"];

  // Where the end of a run shows: at link, but on the same page where the
  // reader is, to keep what is filtered and which page of a list shows.
  function address(link) {
    const to = new URL(link, location.href);
    const here = to.pathname === location.pathname && (!to.search || to.href === location.href);
    if (!here) return to;
    const at = new URL(location.href);
    for (const name of ONCE) at.searchParams.delete(name);
    return at;
  }

  // renewFrom shows link in place of view, that of the run's strip. Not over
  // what was typed, and not once a click or a form sent has come first.
  async function renewFrom(link, view) {
    const barred = () => !view.isConnected || view.hasAttribute("aria-busy") || window.kontorLive.dirty(view);
    if (barred()) return;
    const url = address(link);
    let html;
    try {
      html = await (await window.kontorLive.get(url.href)).text();
    } catch (e) {
      return;
    }
    if (barred()) return;
    await renew(html, url);
  }

  window.kontorRenew = { renew, renewFrom, seen, showNew };
})();
