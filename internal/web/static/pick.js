// Picks albums on the wall in place: a click on a cover (or the button of a row)
// keeps it, and only what tells the pick changes. With Shift all albums from the
// last one clicked to this one do as this one does.
//
//	click ─► shown at once ─► POST /auswahl ─► the page it leads to ─► parts swapped
//
// Clicks that follow fast are sent one after the other; the page of the last is
// shown. Without this script, or if it fails, the form goes its usual way.
(function () {
  const view = document.getElementById("view");
  const search = view.querySelector("form[data-typing]");
  const { told, apply, settled } = window.kontorTyped;
  const DROP = "weg", PICK = "dazu";

  let last = ""; // the album clicked last
  let waiting = 0; // clicks not yet answered
  let line = Promise.resolve();
  let usual = false; // the browser is to send the form

  const forms = () => [...view.querySelectorAll('[data-part="list"] form:has([name=album])')];
  const album = (form) => form.elements.album.value;

  // reach are the forms a click means: this one, with Shift back to the last.
  function reach(form, shift) {
    const all = forms();
    const from = shift ? all.findIndex((one) => album(one) === last) : -1;
    if (from < 0) return [form];
    const to = all.indexOf(form);
    return all.slice(Math.min(from, to), Math.max(from, to) + 1);
  }

  function show(form, how) {
    const button = form.elements.wie;
    button.setAttribute("aria-pressed", how === PICK);
    button.value = how === PICK ? DROP : PICK;
  }

  // take shows the page that came: where the same albums are listed only their
  // buttons and the bar, so that no cover is drawn anew.
  function take(page) {
    const now = forms();
    const then = [...page.querySelectorAll('[data-part="list"] form:has([name=album])')];
    if (now.length !== then.length || now.some((form, i) => album(form) !== album(then[i]))) return apply(view, search, page);
    now.forEach((form, i) => {
      const [button, next] = [form.elements.wie, then[i].elements.wie];
      button.value = next.value;
      button.setAttribute("aria-pressed", next.getAttribute("aria-pressed"));
      if (!button.matches(".cover")) button.replaceChildren(...next.childNodes);
    });
    for (const part of ['[data-part="picks"]', "[data-untyped]"]) {
      const [old, next] = [view.querySelector(part), page.querySelector(part)];
      if (old && next) old.replaceChildren(...next.childNodes);
      else if (next) view.querySelector("#filter").prepend(next);
      else old?.remove();
    }
  }

  // send keeps the pick; what comes back is the wall, or the sign-in.
  async function send(url, fields) {
    const res = await fetch(url, { method: "POST", body: fields, cache: "no-store" });
    if (!res.ok) throw new Error(res.status);
    const page = new DOMParser().parseFromString(await res.text(), "text/html");
    if (!page.querySelector("form[data-typing]")) throw window.kontorLive.SIGNED_OUT;
    return page;
  }

  async function keep(form, how, albums) {
    const fields = new URLSearchParams([["wie", how], ...albums.map((one) => ["album", one])]);
    try {
      const page = await send(form.action, fields);
      if (!--waiting && view.isConnected && search.isConnected) take(page);
      told(view, "");
    } catch (e) {
      waiting--;
      told(view, e === window.kontorLive.SIGNED_OUT ? "out" : "lost");
      // Not kept: say so where it was clicked.
      for (const one of forms()) if (albums.includes(album(one))) show(one, how === PICK ? DROP : PICK);
    }
  }

  let shift = false;
  view.addEventListener("click", (event) => {
    if (event.target.closest("[name=wie]")) shift = event.shiftKey;
  }, { capture: true, signal: window.pageSignal });

  view.addEventListener("submit", (event) => {
    const form = event.target;
    // A search under way: the usual way takes its text along (typing.js).
    if (!form.elements.album || !settled()) return;
    event.preventDefault();
    const how = event.submitter.value;
    const meant = reach(form, shift);
    last = album(form);
    meant.forEach((one) => show(one, how));
    waiting++;
    line = line.then(() => keep(form, how, meant.map(album)));
  }, { signal: window.pageSignal });
})();
