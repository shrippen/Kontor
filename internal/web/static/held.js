// The rows of the inbox that stay where they are (inbox.js): a preview or an
// import asked in a row is sent without loading the page, and the row keeps its
// block, open, until the page is opened anew.
(function () {
  const HELD = "halten"; // see heldKey of the server
  const STAYS = ["/eingang/vorschau", "/eingang/einlagern"]; // what a row asks and stays for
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
      tick(ticked);
    });
  }

  // watch sends what the forms of the rows ask: asked is told before, sent
  // after. It returns the query of the page with the held rows, and renews
  // those in a list that is held back as a whole.
  function watch(view, { asked, sent }) {
    const held = new Map(); // folder ─► the block it was in
    const sending = new Set(); // folders whose form is under way

    // Where sending fails the browser does it, which shows why.
    async function send(event) {
      const form = event.target;
      const row = form.closest("[data-row]");
      const action = event.submitter?.getAttribute("formaction") ?? form.getAttribute("action");
      if (event.defaultPrevented || !row || !STAYS.includes(action)) return;
      event.preventDefault();

      const folder = row.dataset.row;
      if (sending.has(folder)) return;
      sending.add(folder);
      if (!held.has(folder)) held.set(folder, row.closest("section, details")?.id ?? "");
      asked();
      sessionStorage.removeItem(window.kontorRow?.LAST); // no load to find the row after

      const body = new URLSearchParams(new FormData(form, event.submitter));
      const res = await fetch(action, { method: "POST", body }).catch(() => null);
      sending.delete(folder);
      if (!res?.ok || new URL(res.url).pathname !== "/eingang") return form.submit();
      form.reset(); // what was typed is sent: nothing of it is lost by renewing
      sent();
    }
    view.addEventListener("submit", send);

    return {
      query() {
        const all = new URLSearchParams(location.search);
        for (const [folder, block] of held) all.append(HELD, `${block}:${folder}`);
        return all.size ? `?${all}` : "";
      },
      renew(next) {
        for (const folder of held.keys()) renew(view, next, folder);
      },
    };
  }

  window.kontorHeld = { watch };
})();
