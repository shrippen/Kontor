// Picks albums on the wall in place: a click on a cover (or the button of a row)
// keeps it, and only what tells the pick changes. With Shift all albums from the
// last one clicked to this one do as this one does.
//
//	click ─► shown at once ─► POST /auswahl ─► the page it leads to ─► parts swapped
//
// Each click is sent at once, so that none is lost if the page is left. After
// several, or with a search between, the page is asked for as it is then. Without
// this script the form goes its usual way.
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
  let under = 0; // bytes on their way
  async function send(url, fields) {
    const size = fields.toString().length;
    under += size;
    try {
      const res = await fetch(url, { method: "POST", body: fields, cache: "no-store", keepalive: under < KEPT_BYTES });
      if (!res.ok) throw new Error(res.status);
      const page = new DOMParser().parseFromString(await res.text(), "text/html");
      if (!page.querySelector("form[data-typing]")) throw window.kontorLive.SIGNED_OUT;
      return { page, at: new URL(res.url) };
    } finally {
      under -= size;
    }
  }

  // leave goes on as a link does, so that what plays plays on (swap.js).
  function leave(view, at) {
    const link = Object.assign(document.createElement("a"), { href: at.href, hidden: true });
    view.append(link);
    link.click();
  }

  window.kontorPick = { DROP, forms, album, reach, show, take, send, leave };
})();

(function () {
  const ONLY = "nur"; // in the address: only the picked show
  const SETTLE_MS = 300; // a look whether the search is over
  const view = document.getElementById("view");
  const search = view.querySelector("form[data-typing]");
  const { told, settled, fetched } = window.kontorTyped;
  const { DROP, forms, album, reach, show, take, send, leave } = window.kontorPick;

  let last = ""; // the album clicked last
  let kept = null; // the albums picked before the clicks under way
  let wrong = ""; // what went wrong with one of them
  let alone = true; // one click was under way, and nothing else
  const sending = new Map(); // album -> its last click, until answered

  const pressed = () => new Set(forms(view).filter((form) => form.elements.wie.value === DROP).map(album));
  const here = () => view.isConnected && search.isConnected;

  // arrive shows what is kept once all clicks are answered: the answer to a
  // single one, else the page as it is now.
  async function arrive(answer, from) {
    if (!here()) return;
    if (!settled()) return setTimeout(() => sending.size || arrive(null, from), SETTLE_MS);
    let page = location.href === from ? answer?.page : null;
    if (!page) {
      const asked = location.href;
      page = (await fetched(asked)).page;
      if (!here() || sending.size) return;
      if (page && (location.href !== asked || !settled())) return arrive(null, from);
    }
    if (page) return take(view, search, page);
    forms(view).forEach((one) => show(one, kept.has(album(one))));
  }

  // done ends the clicks under way with the last answer.
  function done(answer, from) {
    if (!here()) return;
    told(view, wrong);
    // The last of the picked is gone, and with it their view.
    if (answer && answer.at.searchParams.has(ONLY) !== new URL(from).searchParams.has(ONLY)) return leave(view, answer.at);
    arrive(alone ? answer : null, from);
  }

  // keep sends a click at once, but after an earlier one on the same album.
  async function keep(form, how, albums) {
    const from = location.href;
    const fields = new URLSearchParams([["wie", how], ...albums.map((one) => ["album", one])]);
    const before = albums.map((one) => sending.get(one)).filter(Boolean);
    const sent = (before.length ? Promise.allSettled(before) : Promise.resolve()).then(() => send(form.action, fields));
    albums.forEach((one) => sending.set(one, sent));

    let answer = null;
    try {
      answer = await sent;
    } catch (e) {
      wrong = e === window.kontorLive.SIGNED_OUT ? "out" : "lost";
    }
    for (const one of albums) if (sending.get(one) === sent) sending.delete(one);
    if (!sending.size) done(answer, from);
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
    alone = !sending.size;
    if (alone) [kept, wrong] = [pressed(), ""];
    const how = event.submitter.value;
    const meant = reach(forms(view), form, last, shift);
    last = album(form);
    meant.forEach((one) => show(one, how !== DROP));
    keep(form, how, meant.map(album));
  }, { capture: true, signal: window.pageSignal });
})();
