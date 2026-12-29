// After a button the page stays where it was, and what came new is in view.
(function () {
  const PLACE = "kontor-book-place";
  const form = document.getElementById("buch");
  const folder = form.elements.folder.value;
  const kept = JSON.parse(sessionStorage.getItem(PLACE) ?? "null");
  sessionStorage.removeItem(PLACE);
  form.addEventListener("submit", (event) => {
    // Taking the book in leads away: no place to come back to.
    if (event.submitter?.getAttribute("formaction")?.endsWith("/einlagern")) return;
    sessionStorage.setItem(PLACE, JSON.stringify({ folder, y: scrollY, seen: window.kontorRenew.seen() }));
  });
  if (kept?.folder !== folder) return;

  // Once loaded: the browser would jump to "#audible" or the top after this.
  addEventListener("pageshow", () => {
    scrollTo({ top: kept.y, behavior: "instant" });
    window.kontorRenew.showNew(kept.seen);
  }, { once: true, signal: window.pageSignal });
})();
// A wrong field in a closed fold opens it, so that the browser can point to
// it. The form asks for this check only with JavaScript: without, the server
// says what is wrong.
(function () {
  const form = document.getElementById("buch");
  form.noValidate = false;
  form.addEventListener("invalid", (event) => {
    const fold = event.target.closest("details");
    if (!fold || fold.open) return;
    fold.open = true;
    // The first wrong field is asked again once it shows: focus and bubble
    // go to it. A field further up has them already.
    if (event.target !== form.querySelector("input:invalid, textarea:invalid")) return;
    // Two frames: in the first the field does not show yet.
    requestAnimationFrame(() => requestAnimationFrame(() => event.target.reportValidity()));
  }, true);
})();
