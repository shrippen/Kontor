// Finds a row and a control of the inbox again after its parts were swapped
// (inplace.js). A control is known by what it is and does, never by its place:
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

  // refocus gives the focus back: to the control itself, else to the one that
  // is the same if only one is, else to its row.
  function refocus(view, { el, row, nature: was }) {
    if (el.isConnected) return el.focus({ preventScroll: true });
    const li = row ? rowNamed(view, row) : null;
    const same = was ? [...(li ?? view).querySelectorAll(FOCUSABLE)].filter((one) => rowOf(one) === row && nature(one) === was) : [];
    if (li && !li.hasAttribute("tabindex")) li.tabIndex = -1;
    (same.length === 1 ? same[0] : li ?? document.getElementById("view")).focus({ preventScroll: true });
  }

  window.kontorFocus = { rowOf, rowNamed, foldKey, nature, refocus };
})();
