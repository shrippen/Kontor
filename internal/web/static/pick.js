// Picks albums on the wall in place: a click on a cover (or the button of a row)
// keeps it, and only what tells the pick changes. With Shift all albums from the
// last one clicked to this one do as this one does.
//
//	click ─► shown at once ─► POST /auswahl ─► the page it leads to ─► parts swapped
//
// Each click is sent at once, so that none is lost if the page is left; what the
// answer to the last says is shown. Without this script, or if it fails, the form goes its usual way.
(function () {
  const PICK = "dazu", DROP = "weg";
  const KEPT_BYTES = 60_000; // a browser sends no more once the page is left

  const forms = (page) => [...page.querySelectorAll('[data-part="list"] form:has([name=album])')];
  const album = (form) => form.elements.album.value;

  // reach are the forms a click means: this one, with Shift back to the last.
  function reach(all, form, last, shift) {
    const from = shift ? all.findIndex((one) => album(one) === last) : -1;
    if (from < 0) return [form];
    const to = all.indexOf(form);
    return all.slice(Math.min(from, to), Math.max(from, to) + 1);
  }

  function show(form, picked) {
    const button = form.elements.wie;
    button.setAttribute("aria-pressed", picked);
    button.value = picked ? DROP : PICK;
  }

  // take shows the page that came: where the same albums are listed only their
  // buttons and the bar, so that no cover is drawn anew.
  function take(view, search, page) {
    const [now, then] = [forms(view), forms(page)];
    if (now.length !== then.length || now.some((form, i) => album(form) !== album(then[i]))) return window.kontorTyped.apply(view, search, page);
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

  // send keeps the pick, also if the page is left meanwhile; what comes back is
  // the wall and its address, or the sign-in.
  async function send(url, fields) {
    const body = fields.toString();
    const res = await fetch(url, { method: "POST", body: fields, cache: "no-store", keepalive: body.length < KEPT_BYTES });
    if (!res.ok) throw new Error(res.status);
    const page = new DOMParser().parseFromString(await res.text(), "text/html");
    if (!page.querySelector("form[data-typing]")) throw window.kontorLive.SIGNED_OUT;
    return { page, at: new URL(res.url) };
  }

  window.kontorPick = { DROP, forms, album, reach, show, take, send };
})();

(function () {
  const ONLY = "nur"; // in the address: only the picked show
  const view = document.getElementById("view");
  const search = view.querySelector("form[data-typing]");
  const { told, settled } = window.kontorTyped;
  const { DROP, forms, album, reach, show, take, send } = window.kontorPick;

  let last = ""; // the album clicked last
  let waiting = 0; // clicks not yet answered
  let kept = pressed(); // the albums picked as the server last said

  function pressed() {
    return new Set(forms(view).filter((form) => form.elements.wie.value === DROP).map(album));
  }

  // arrive shows the answer to the last click, unless the page is about
  // something else by now.
  function arrive({ page, at }, from) {
    if (!view.isConnected || !search.isConnected || location.href !== from || !settled()) return;
    // The last of the picked is gone, and with it their view.
    if (at.searchParams.has(ONLY) !== new URL(from).searchParams.has(ONLY)) return leave(at);
    take(view, search, page);
    kept = pressed();
  }

  // leave goes on as a link does, so that what plays plays on (swap.js).
  function leave(at) {
    const link = Object.assign(document.createElement("a"), { href: at.href, hidden: true });
    view.append(link);
    link.click();
  }

  async function keep(form, how, albums) {
    const from = location.href;
    const fields = new URLSearchParams([["wie", how], ...albums.map((one) => ["album", one])]);
    waiting++;
    try {
      const answer = await send(form.action, fields);
      waiting--;
      if (!waiting) arrive(answer, from);
      told(view, "");
    } catch (e) {
      waiting--;
      told(view, e === window.kontorLive.SIGNED_OUT ? "out" : "lost");
      if (!waiting) forms(view).forEach((one) => show(one, kept.has(album(one))));
    }
  }

  let shift = false;
  view.addEventListener("click", (event) => {
    if (event.target.closest("[name=wie]")) shift = event.shiftKey;
  }, { capture: true, signal: window.pageSignal });

  // Before typing.js, which else takes the click for one that leaves.
  view.addEventListener("submit", (event) => {
    const form = event.target;
    // A search under way: the usual way takes its text along.
    if (!form.elements.album || !settled()) return;
    event.preventDefault();
    const how = event.submitter.value;
    const meant = reach(forms(view), form, last, shift);
    last = album(form);
    meant.forEach((one) => show(one, how !== DROP));
    keep(form, how, meant.map(album));
  }, { capture: true, signal: window.pageSignal });
})();
