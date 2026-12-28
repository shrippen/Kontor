// Swaps the parts of the inbox (data-inbox-part) for those of a page fetched
// anew, so that open folders, the place on the page, the focus and a list
// fetched to listen to stay as they are (inbox.js).
(function () {
  const parts = (view) => [...view.querySelectorAll("[data-inbox-part]")];
  const rowOf = (el) => el.closest("[data-row]")?.dataset.row ?? "";
  const rowNamed = (view, folder) => view.querySelector(`[data-row="${CSS.escape(folder)}"]`);
  // A fold is known by its row and what it is; its label may count or change.
  const foldKey = (fold) => [rowOf(fold), fold.classList.contains("actions") ? "actions" : fold.id || fold.querySelector("summary").textContent.replace(/\d+/g, "")].join("|");
  const FOCUSABLE = "a[href], button, input, select, textarea, summary";

  // place notes what the eye and the keyboard are at.
  function place(view) {
    const shown = [...view.querySelectorAll("[data-row]")].filter((li) => li.getClientRects().length && li.getBoundingClientRect().bottom > 0);
    const at = document.activeElement;
    const inList = parts(view).some((part) => part.contains(at));
    const row = inList ? at.closest("[data-row]") : null;
    return {
      anchors: (row ? [row, ...shown] : shown).map((li) => [li.dataset.row, li.getBoundingClientRect().top]),
      focus: inList && { row: rowOf(at), index: row ? [...row.querySelectorAll(FOCUSABLE)].indexOf(at) : -1, href: at.getAttribute("href") },
    };
  }

  function restore(view, { anchors, focus }) {
    for (const [folder, top] of anchors) {
      const row = rowNamed(view, folder);
      if (!row?.getClientRects().length) continue;
      scrollBy({ top: row.getBoundingClientRect().top - top, behavior: "instant" });
      break;
    }
    if (!focus) return;
    const row = focus.row ? rowNamed(view, focus.row) : null;
    const to = row ? row.querySelectorAll(FOCUSABLE)[focus.index] ?? row : focus.href && view.querySelector(`a[href="${CSS.escape(focus.href)}"]`);
    (to || document.getElementById("view")).focus({ preventScroll: true });
  }

  // bulk adds or drops the bar for many folders, which comes with the first.
  function bulk(view, next) {
    const [has, gets] = [view.querySelector("#many"), next.querySelector("#many")];
    if (has && !gets) has.remove();
    if (has || !gets) return;
    view.querySelector('[data-inbox-part="how"]').before(document.importNode(gets, true));
    document.body.append(Object.assign(document.createElement("script"), { src: "/static/bar.js" }));
  }

  // apply puts the parts of next into view.
  function apply(view, next) {
    const at = place(view);
    const folds = new Map([...view.querySelectorAll("[data-inbox-part] details")].map((f) => [foldKey(f), f.open]));
    const lists = [...view.querySelectorAll("[data-row] [data-loader]")].filter((l) => l.querySelector("[data-loaded]").hasChildNodes()).map((l) => [rowOf(l), l]);

    for (const part of parts(view)) {
      part.replaceChildren(...next.querySelector(`[data-inbox-part="${part.dataset.inboxPart}"]`).childNodes);
    }
    bulk(view, next);
    for (const fold of view.querySelectorAll("[data-inbox-part] details")) {
      fold.open = folds.get(foldKey(fold)) ?? fold.open;
    }
    for (const [folder, list] of lists) rowNamed(view, folder)?.querySelector("[data-loader]")?.replaceWith(list);
    view.dataset.inbox = next.dataset.inbox;
    dispatchEvent(new PageTransitionEvent("pageshow")); // the player marks the rows
    restore(view, at);
  }

  // edited says whether something in the list would be lost.
  const edited = (view) => [...parts(view), view.querySelector("#many")].some((part) => part && window.kontorLive.dirty(part));

  window.kontorInPlace = { apply, edited };
})();
