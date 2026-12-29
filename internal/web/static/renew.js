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

  // renewFrom asks for url and shows it; false if something was typed or
  // nothing came.
  async function renewFrom(url) {
    const view = document.getElementById("view");
    if (window.kontorLive.dirty(view)) return false;
    let html;
    try {
      html = await (await window.kontorLive.get(url)).text();
    } catch (e) {
      return false;
    }
    if (!view.isConnected) return true; // another page was swapped in
    if (window.kontorLive.dirty(view)) return false;
    await renew(html, new URL(url, location.href));
    return true;
  }

  window.kontorRenew = { renew, renewFrom, seen, showNew };
})();
