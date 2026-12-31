// The book of the rows the inbox holds (held.js): which they are, how the page
// is asked for them, and how one is replaced in a list that is held back.
(function () {
  const HELD = "halten"; // see heldKey of the server
  const { rowNamed } = window.kontorFocus;

  // replaceRow puts the row of next in place of the one shown. Its tick stays;
  // something typed in it keeps it.
  function replaceRow(view, next, folder) {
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
      if (fresh.dataset.anew !== undefined) li.dataset.anew = "";
      tick(ticked);
    });
  }

  const LEFT = ["stored", "gone"]; // what a row does whose folder left the inbox

  // heldRows are the held rows: folder ─► its block, its time, the preview it
  // showed. query names them for the page fetched.
  function heldRows(view) {
    const held = new Map();

    // note keeps the number of the preview a row shows: what takes its folder
    // later than that is told as its own.
    const note = (folder, change, row) => {
      const at = held.get(folder);

      // What left and is there again is another album: no number of the old
      // one is its own.
      const doing = row?.dataset.doing;
      if (doing !== undefined) {
        const left = LEFT.includes(doing);
        if (at.left && !left) at.change = 0;
        at.left = left;
      }
      // So it is where the first left unseen, in a hidden tab: the server tells.
      if (row?.dataset.anew !== undefined) {
        at.change = 0;
        delete row.dataset.anew; // once: a number noted later is its own
      }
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
          const row = rowNamed(view, folder);
          note(folder, row?.dataset.change, row);
          all.append(HELD, `${at.block}@${at.since}@${at.change}:${folder}`);
        }
        return all.size ? `?${all}` : "";
      },
    };
  }

  window.kontorHeldRows = { replaceRow, heldRows };
})();
