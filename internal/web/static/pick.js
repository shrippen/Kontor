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
  const ONLY = "nur"; // in the address: only the picked show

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

  // ended is true once the last of the picked is gone, and with it their view:
  // it goes on to the wall as a link does, so that what plays plays on (swap.js).
  function ended(view, page) {
    const wall = new URL(location.href);
    if (!wall.searchParams.has(ONLY) || page.querySelector("#filter [data-untyped]")) return false;
    wall.searchParams.delete(ONLY);
    const link = Object.assign(document.createElement("a"), { href: wall.href, hidden: true });
    view.append(link);
    link.click();
    return true;
  }

  window.kontorPick = { DROP, forms, album, reach, show, take, ended };
})();

(function () {
  const SETTLE_MS = 300;
  const KEPT_BYTES = 60_000; // a browser sends no more once the page is left

  // post keeps the pick, also if the page is left meanwhile; what comes back is
  // the wall, or the sign-in.
  let under = 0; // bytes on their way
  async function post(url, fields) {
    const size = fields.toString().length;
    under += size;
    try {
      const res = await fetch(url, { method: "POST", body: fields, cache: "no-store", keepalive: under < KEPT_BYTES });
      if (!res.ok) throw new Error(res.status);
      const page = new DOMParser().parseFromString(await res.text(), "text/html");
      if (!page.querySelector("form[data-typing]")) throw window.kontorLive.SIGNED_OUT;
      return page;
    } finally {
      under -= size;
    }
  }

  // send sends a click at once, but after an earlier one on the same album.
  const sending = new Map(); // album -> its last click, until answered
  async function send(url, how, albums) {
    const fields = new URLSearchParams([["wie", how], ...albums.map((one) => ["album", one])]);
    const before = albums.map((one) => sending.get(one)).filter(Boolean);
    const sent = (before.length ? Promise.allSettled(before) : Promise.resolve()).then(() => post(url, fields));
    albums.forEach((one) => sending.set(one, sent));
    try {
      return await sent;
    } finally {
      for (const one of albums) if (sending.get(one) === sent) sending.delete(one);
    }
  }

  // pause is the time until the next look whether the search is over.
  const pause = () => new Promise((done) => setTimeout(done, SETTLE_MS));

  window.kontorSend = { send, sending, pause };
})();

(function () {
  const view = document.getElementById("view");
  const search = view.querySelector("form[data-typing]");
  const { told, settled, fetched } = window.kontorTyped;
  const { DROP, forms, album, reach, show, take, ended } = window.kontorPick;
  const { send, sending, pause } = window.kontorSend;

  let last = ""; // the album clicked last
  let round = 0; // counts clicks and looks: an answer to an older one is late
  let wrong = ""; // what went wrong since nothing was under way
  let alone = true; // one click was under way since then, no more
  const kept = new Map(); // album clicked since then -> whether it is kept as picked

  // finish shows what is kept once all clicks are answered: the answer to a
  // single one, else the page as it is now.
  async function finish(answer, from) {
    const mine = ++round;
    const late = () => mine !== round || !view.isConnected || !search.isConnected;
    if (late()) return;
    told(view, wrong);
    while (!settled() && !late()) await pause();
    if (late()) return;

    const at = location.href;
    let page = alone && at === from ? answer : null;
    if (!page) {
      const got = await fetched(at);
      if (late()) return;
      if (location.href !== at || !settled()) return finish(null, "");
      page = got.page;
      told(view, wrong ||= got.wrong ?? "");
    }
    if (!page) return forms(view).forEach((one) => kept.has(album(one)) && show(one, kept.get(album(one))));

    if (!ended(view, page)) take(view, search, page);
  }

  async function keep(form, how, albums) {
    const from = location.href;
    let answer = null;
    try {
      answer = await send(form.action, how, albums);
      albums.forEach((one) => kept.set(one, how !== DROP));
    } catch (e) {
      wrong = e === window.kontorLive.SIGNED_OUT ? "out" : "lost";
    }
    if (!sending.size) finish(answer, from);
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
    round++;
    alone = !sending.size;
    if (alone) wrong = "";
    const how = event.submitter.value;
    const meant = reach(forms(view), form, last, shift);
    last = album(form);
    for (const one of meant) {
      if (!sending.has(album(one))) kept.set(album(one), one.elements.wie.value === DROP);
      show(one, how !== DROP);
    }
    keep(form, how, meant.map(album));
  }, { capture: true, signal: window.pageSignal });
})();
