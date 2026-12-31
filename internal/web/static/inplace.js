// Swaps the parts of the inbox (data-inbox-part) for those of a page fetched
// anew, so that open folders, the place on the page, the focus and a list
// fetched to listen to stay as they are (inbox.js).
(function () {
  const parts = (view) => [...view.querySelectorAll("[data-inbox-part]")];
  const { rowOf, rowNamed, keepFolds, noteFocus, refocusStill } = window.kontorFocus;

  // blockOf names the block a row is in: ready, yours, at work, stored.
  const blockOf = (li) => li.closest("section, details")?.id ?? "";

  // place notes what the eye and the keyboard are at.
  function place(view) {
    // In sight is what reaches below the header, which covers the top.
    const top = document.querySelector("body > .nav")?.getBoundingClientRect().bottom ?? 0;
    const shown = [...view.querySelectorAll("[data-row]")].filter((li) => li.getClientRects().length && li.getBoundingClientRect().bottom > top);
    const at = document.activeElement;
    const inList = parts(view).some((part) => part.contains(at));
    const row = inList ? at.closest("[data-row]") : null;
    return {
      anchors: (shown.includes(row) ? [row, ...shown] : shown).map((li) =>
        ({ folder: li.dataset.row, block: blockOf(li), top: li.getBoundingClientRect().top, focused: li === row })),
      focus: inList && noteFocus(at),
    };
  }

  // hold scrolls so that a row stays where it was: the first that stays in its
  // block, as one that moves to another would take the page along. Else any
  // that is still there, but the focused one; at the top of the page none, as
  // its head is what is looked at.
  function hold(view, anchors) {
    const there = anchors.map((was) => ({ ...was, li: rowNamed(view, was.folder) })).filter(({ li }) => li?.getClientRects().length);
    const anchor = there.find(({ li, block }) => blockOf(li) === block) ?? (scrollY > 0 ? there.find(({ focused }) => !focused) : undefined);
    if (anchor) scrollBy({ top: anchor.li.getBoundingClientRect().top - anchor.top, behavior: "instant" });
  }

  function restore(view, { anchors, focus }) {
    hold(view, anchors);
    if (focus) refocusStill(view, focus);
  }

  // bulk adds or drops the bar for many folders, which comes with the first.
  function bulk(view, next) {
    const [has, gets] = [view.querySelector("#many"), next.querySelector("#many")];
    if (has && !gets) has.remove();
    if (has || !gets) return;
    view.querySelector('[data-inbox-part="how"]').before(document.importNode(gets, true));
    const build = document.querySelector('meta[name="kontor-build"]').content;
    document.body.append(Object.assign(document.createElement("script"), { src: `/static/bar.js?v=${build}` }));
  }

  // keeping runs swap; open folds, fetched lists, scroll and focus stay.
  function keeping(view, swap) {
    const at = place(view);
    const refold = keepFolds(view, "[data-inbox-part] details");
    const lists = [...view.querySelectorAll("[data-row] [data-loader]")].filter((l) => l.querySelector("[data-loaded]").hasChildNodes()).map((l) => [rowOf(l), l]);
    swap();
    refold(view);
    for (const [folder, list] of lists) rowNamed(view, folder)?.querySelector("[data-loader]")?.replaceWith(list);
    dispatchEvent(new PageTransitionEvent("pageshow")); // the player marks the rows
    restore(view, at);
  }

  // apply puts the parts of next into view.
  function apply(view, next) {
    keeping(view, () => {
      for (const part of parts(view)) {
        part.replaceChildren(...next.querySelector(`[data-inbox-part="${part.dataset.inboxPart}"]`).childNodes);
      }
      bulk(view, next);
      view.dataset.inbox = next.dataset.inbox;
    });
  }

  // edited says whether something in the list would be lost.
  const edited = (view) => [...parts(view), view.querySelector("#many")].some((part) => part && window.kontorLive.dirty(part));

  window.kontorInPlace = { apply, keeping, edited };
})();
