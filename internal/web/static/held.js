// The rows of the inbox that stay where they are (inbox.js): a preview or an
// import asked in a row is sent without loading the page, and the row keeps its
// block, open, until the page is opened anew.
(function () {
  const STAYS = ["/eingang/vorschau", "/eingang/einlagern"]; // what a row asks and stays for
  const { replaceRow, heldRows } = window.kontorHeldRows;
  const { post, SIGN_IN, SIGNED_OUT } = window.kontorLive;

  // watch sends what the forms of the rows ask: asked is told before, sent
  // after. It returns the query of the page with the held rows, and replaces
  // those in a list that is held back as a whole.
  function watch(view, { asked, sent }) {
    const held = heldRows(view);
    const sending = new Set(); // folders whose form is under way

    // What is sent is never sent a second time: refused or unanswered, the
    // page says so (swap.js); signed out, the sign-in is shown.
    async function send(event) {
      const form = event.target;
      const row = form.closest("[data-row]");
      const action = event.submitter?.getAttribute("formaction") ?? form.getAttribute("action");
      if (event.defaultPrevented || !row || !STAYS.includes(action)) return;
      event.preventDefault();

      const folder = row.dataset.row;
      if (sending.has(folder)) return;
      sending.add(folder);
      document.querySelector("#view [data-sorry]")?.remove(); // said of the sending before

      held.hold(row);
      const body = new URLSearchParams(new FormData(form, event.submitter));
      held.note(folder, body.get("change") ?? row.dataset.change, row);
      asked();

      let res = null; // stays null without an answer
      try {
        res = await post(action, body);
      } catch (e) {
        if (e === SIGNED_OUT) return location.assign(SIGN_IN);
      }
      sending.delete(folder);
      if (res?.redirected && new URL(res.url).pathname !== "/eingang") return location.assign(res.url);
      if (res?.ok && res.redirected) { // done: the server leads back to the list
        form.reset(); // what was typed is sent: nothing of it is lost by replacing the list
      } else {
        window.kontorSorry(res && { res, text: await res.text().catch(() => "") });
      }
      sent();
    }
    view.addEventListener("submit", send);

    return {
      query: held.query,
      replaceRows(next) {
        for (const folder of held.folders()) replaceRow(view, next, folder);
      },
    };
  }

  window.kontorHeld = { watch };
})();
