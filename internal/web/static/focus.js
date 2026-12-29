// Keeps folds and focus across a swap of the parts of the inbox (inplace.js)
// or of the whole page (renew.js). A control is known by what it is and does, never by its place:
// a new preview puts buttons above others.
(function () {
  const FOCUSABLE = "a[href], button, input, select, textarea, summary";
  const rowOf = (el) => el.closest("[data-row]")?.dataset.row ?? "";
  const rowNamed = (view, folder) => view.querySelector(`[data-row="${CSS.escape(folder)}"]`);
  // A fold is known by its row and what it is; its label may count or change.
  const foldKey = (fold) => [rowOf(fold), fold.classList.contains("actions") ? "actions" : fold.id || fold.querySelector("summary").textContent.replace(/\d+/g, "")].join("|");

  // nature is what a control is and does. The hidden fields of its form count:
  // the store button of another preview is another button.
  function nature(el) {
    if (el.matches("summary")) return foldKey(el.parentElement);
    const form = el.form;
    const sent = [...(form?.elements ?? [])].filter((field) => field.type === "hidden").map((field) => [field.name, field.value]);
    return JSON.stringify([el.tagName, el.type, el.name, el.matches("button") ? el.value : "", el.getAttribute("formaction") ?? form?.getAttribute("action"),
      el.getAttribute("href"), el.matches("input, select, textarea") ? "" : el.textContent.trim(), sent]);
  }

  // keepFolds notes which folds below root that match selector are open; what
  // it returns sets those of next so.
  function keepFolds(root, selector) {
    const folds = new Map([...root.querySelectorAll(selector)].map((f) => [foldKey(f), f.open]));
    return (next) => {
      for (const fold of next.querySelectorAll(selector)) fold.toggleAttribute("open", folds.get(foldKey(fold)) ?? fold.open);
    };
  }

  const noteFocus = (el) => ({ el, row: rowOf(el), nature: nature(el) });

  // refocus gives the focus back: to the control itself, else to the one that
  // is the same if only one is, else to its row.
  function refocus(view, { el, row, nature: was }) {
    if (el.isConnected) return el.focus({ preventScroll: true });
    const li = row ? rowNamed(view, row) : null;
    const same = was ? [...(li ?? view).querySelectorAll(FOCUSABLE)].filter((one) => rowOf(one) === row && nature(one) === was) : [];
    if (li && !li.hasAttribute("tabindex")) li.tabIndex = -1;
    (same.length === 1 ? same[0] : li ?? document.getElementById("view")).focus({ preventScroll: true });
  }

  // refocusStill is refocus without moving the page: bar.js scrolls to what gets
  // the focus, unless the page says it is only coming back.
  function refocusStill(view, focus) {
    const page = document.getElementById("view");
    page.dataset.restoring = "";
    refocus(view, focus);
    delete page.dataset.restoring;
  }

  window.kontorFocus = { rowOf, rowNamed, foldKey, nature, refocus, keepFolds, noteFocus, refocusStill };
})();
