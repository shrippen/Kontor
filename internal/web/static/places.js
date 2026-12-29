// The book of the rows the inbox holds (held.js): which they are, how the page
// is asked for them, and how one is renewed in a list that is held back.
(function () {
  const HELD = "halten"; // see heldKey of the server
  const { rowNamed } = window.kontorFocus;

  // renew puts the row of next in place of the one shown. Its tick stays;
  // something typed in it keeps it.
  function renew(view, next, folder) {
    const [li, fresh] = [rowNamed(view, folder), rowNamed(next, folder)];
    if (!li || !fresh) return;
    const tick = (on) => {
      const box = li.querySelector("input[name=pick]");
      if (box) box.checked = on;
    };
    const ticked = li.querySelector("input[name=pick]")?.checked;
    tick(false);
    if (window.kontorLive.dirty(li)) return tick(ticked);

    window.kontorInPlace.keeping(view, () => {
      li.replaceChildren(...fresh.cloneNode(true).childNodes);
      li.dataset.doing = fresh.dataset.doing;
      li.dataset.change = fresh.dataset.change ?? li.dataset.change;
      tick(ticked);
    });
  }

  // places are the held rows: folder ─► its block, its time, the preview it
  // showed. query names them for the page fetched.
  function places(view) {
    const held = new Map();

    // note keeps the number of the preview a row shows: what takes its folder
    // later than that is told as its own.
    const note = (folder, change) => {
      const at = held.get(folder);
      at.change = Math.max(at.change, Number(change ?? 0));
    };

    return {
      note,
      folders: () => held.keys(),
      // Block and time keep a row in its place, also once it is gone.
      hold(row) {
        const block = row.closest("section, details")?.id ?? "";
        if (!held.has(row.dataset.row)) held.set(row.dataset.row, { block, since: row.dataset.since, change: 0 });
      },
      query() {
        const all = new URLSearchParams(location.search);
        for (const [folder, at] of held) {
          note(folder, rowNamed(view, folder)?.dataset.change);
          all.append(HELD, `${at.block}@${at.since}@${at.change}:${folder}`);
        }
        return all.size ? `?${all}` : "";
      },
    };
  }

  window.kontorPlaces = { renew, places };
})();
