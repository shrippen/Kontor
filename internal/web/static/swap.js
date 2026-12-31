// While something plays, a page is not loaded anew: it is fetched and its
// content swapped in below the bar, so that the sound goes on (player.js).
// With the bar closed the browser loads every page as it always does.
//
//	link, form ─► fetch ─► a Kontor page of this build? ─► swap content
//	                              └─ else: load it the normal way, never
//	                                 sending a POST a second time
//
// Scripts of a page run once per page shown. What they add to window or
// document ends with window.pageSignal; their timers ask if their element is
// still there. "pageshow" is sent after each swap, as after a load.
const player = document.getElementById("player");
const build = document.querySelector('meta[name="kontor-build"]').content;
const SWAP = "X-Kontor-Swap";
const MOVED = "X-Kontor-Moved";
const KANTE = `/static/kante/shrippen.js?v=${build}`; // as the pages name it
const MOVES = 5; // redirects followed
const LINE_END = /\r\n|\r|\n/g;

let page = new AbortController();
window.pageSignal = page.signal;

const path = (url) => url.pathname + url.search;
const here = () => path(location);
const newId = () => Date.now() + Math.random();
const scrollPositions = new Map(); // history entry ─► where it was left
let entry = history.state?.kontor ?? newId(); // whose content is shown
let shown = here();
let swapped = false;
let turn = 0; // of the latest visit; an older one is dropped
let asking = null; // aborts the GET under way
const sent = new WeakSet(); // forms under way; a swap brings new ones
history.replaceState({ kontor: entry }, "", location.href);

// As a reload, keeping the place on the page, for scripts that want one.
window.kontorReload = () => (player.hidden ? location.reload() : visit(new URL(location.href), { keep: true }));

// To url, as a load, but swapped in while something plays (upload.js).
window.kontorGo = (url) => (player.hidden ? location.assign(url) : visit(url, {}));

// Shows the page just fetched from url in place of this one, keeping the place
// on it (await.js); false if that takes a load. ready may change what comes and
// returns what puts the reader's place back once it is in.
window.kontorShow = async (html, url, ready) => {
  const next = ours(html);
  if (!next) return false;
  const placed = ready(next) ?? (() => {});
  asking?.abort();
  await show(next, { url }, { keep: true, placed }, ++turn);
  return true;
};

// load has the browser load url. To an address that differs only in "#…" it
// would jump instead, so that one is set and the page loaded anew.
function load(url) {
  if (path(url) !== here()) return location.assign(url);
  history.replaceState(history.state, "", url.href);
  location.reload();
}

// answer asks for url and follows where a redirect leads.
async function answer(url, body, signal) {
  let res, moved;
  for (let i = 0; i <= MOVES; i++) {
    res = await fetch(url, { method: body ? "POST" : "GET", body, signal, headers: { [SWAP]: "1" }, cache: body ? "default" : "no-cache" });
    const to = res.headers.get(MOVED);
    if (!to) break;
    const next = new URL(to, url);
    if (!next.hash) next.hash = url.hash;
    [url, body, moved] = [next, undefined, true];
    if (url.origin !== location.origin) return { url, moved, res: null, text: "" };
  }
  if (res.redirected) [url, body, moved] = [new URL(res.url), undefined, true];
  return { url, moved, res, text: await res.text() };
}

// parse reads an answer that is a page of this build with a sign-in, else
// null: the sign-in page has no bar.
function parse(got) {
  if (!got.res?.headers.get("Content-Type")?.startsWith("text/html")) return null;
  return ours(got.text);
}

function ours(html) {
  const next = new DOMParser().parseFromString(html, "text/html");
  const same = next.querySelector('meta[name="kontor-build"]')?.content === build;
  return same && next.getElementById("player") && next.getElementById("view") ? next : null;
}

// visit shows url in place. how.body makes it a POST; how.pop is a step in
// the history, how.keep the same page again.
async function visit(url, how) {
  const mine = ++turn;
  const post = how.body !== undefined;
  asking?.abort(); // never a POST: the server may be at work
  asking = post ? null : new AbortController();
  document.getElementById("view").setAttribute("aria-busy", "true");

  let got, next;
  try {
    got = await answer(url, how.body, asking?.signal);
    next = parse(got);
  } catch (e) {
    if (mine !== turn) return;
    return post ? sorry("") : load(url);
  }
  if (mine !== turn) return;
  if (next) return show(next, got, how, mine);

  // Not to be swapped in: loaded the normal way, if that sends no POST.
  if (!post || got.moved) return load(got.url);
  sorry(whyRefused(got));
}

// whyRefused is what a refused form says: the sentence of an error page of
// Kontor, or an answer of plain text.
function whyRefused(got) {
  const type = got.res.headers.get("Content-Type") ?? "";
  if (type.startsWith("text/plain")) return got.text;
  const page = new DOMParser().parseFromString(got.text, "text/html");
  return page.querySelector("[data-problem] p")?.textContent ?? "";
}

// sorry says in the page that the answer to a form cannot be shown: sending
// it again could do it twice.
function sorry(why) {
  const view = document.getElementById("view");
  view.removeAttribute("aria-busy");
  view.querySelector("[data-sorry]")?.remove();
  const box = document.createElement("section");
  box.className = "callout callout-warn";
  box.dataset.sorry = "";
  box.setAttribute("role", "alert");
  const text = document.createElement("p");
  text.textContent = [why.trim(), player.dataset.unsure].filter(Boolean).join(" — ");
  const link = document.createElement("a");
  link.href = location.href;
  link.textContent = player.dataset.reload;
  box.append(text, link);
  view.prepend(box);
  box.scrollIntoView({ block: "nearest" });
}

// Others that send a form say its refusal the same way; null: no answer.
window.kontorSorry = (got) => sorry(got ? whyRefused(got) : "");

// remember gives the page shown its entry in the history.
function remember(next, got, how) {
  // A POST that answers with a page keeps the address it was sent from,
  // which can be loaded again; what the page names is read from its own.
  const direct = how.body !== undefined && !got.moved;
  if (direct) absolute(next, got.url);
  if (!how.pop) {
    scrollPositions.set(entry, scrollY);
    const address = direct ? location.href : got.url.href;
    const same = !direct && (how.keep || got.url.href === location.href);
    if (!same) entry = newId();
    history[same ? "replaceState" : "pushState"]({ kontor: entry }, "", address);
  }
  shown = here();
}

// arrive does what a load does: scrolls to the place or the anchor, starts the
// keyboard at the page and has the title read out.
function arrive(view, url, at, back) {
  const anchor = !back && url.hash && document.getElementById(decodeURIComponent(url.hash.slice(1)));
  if (anchor) anchor.scrollIntoView();
  else scrollTo(0, at);
  view.tabIndex = -1;
  (view.querySelector("[autofocus]") ?? view).focus({ preventScroll: true });
  player.querySelector("[data-said]").textContent = document.title;
}

// show puts the content of next in place of the page.
async function show(next, got, how, mine) {
  history.scrollRestoration = "manual";
  swapped = true;
  const keep = how.keep ? scrollY : 0;
  page.abort();
  page = new AbortController();
  window.pageSignal = page.signal;

  remember(next, got, how);

  const scripts = [...next.body.querySelectorAll("script[src]")].map((s) => s.getAttribute("src"));
  const kante = next.querySelector(`script[src="${KANTE}"]`);
  document.querySelector("[data-renewed]").textContent = ""; // said of the page before

  // By itself (placed) only the view is replaced: the rest may be in use.
  if (how.placed) replaceViewAndMenu(next);
  else swap(next);

  const view = document.getElementById("view");
  if (how.placed) how.placed(view);
  else arrive(view, got.url, how.pop ? scrollPositions.get(entry) ?? 0 : keep, how.pop);

  await Promise.all(scripts.map((src) => run(src, document.body)));
  if (mine !== turn) return;
  if (kante) await fold(view);
  dispatchEvent(new PageTransitionEvent("pageshow"));
}

// swap replaces all but the bar and the frame of the menu: Kante's scroll
// meter hangs on that one.
function swap(next) {
  const root = document.documentElement;
  document.title = next.title;
  root.lang = next.documentElement.lang;
  root.toggleAttribute("data-own-lang", next.documentElement.hasAttribute("data-own-lang"));
  document.querySelector("body > .nav > .nav-inner").replaceWith(document.importNode(next.querySelector("body > .nav > .nav-inner"), true));

  const stays = (el) => el.id === "player" || el.matches(".nav:not(.bottom-nav), [data-renewed]");
  for (const el of [...document.body.children]) {
    if (!stays(el)) el.remove();
  }
  for (const script of next.querySelectorAll("script")) script.remove();
  for (const el of [...next.body.children]) {
    if (!stays(el)) player.before(document.importNode(el, true));
  }
}

// renumber puts the numbers of the menu of next, above and in the bar, into
// this one. Only what a link says is swapped: an open "more" and the focus stay.
function renumber(next) {
  for (const menu of ["body > .nav .nav-links a", "body > .bottom-nav a"]) {
    const fresh = [...next.querySelectorAll(menu)];
    for (const link of document.querySelectorAll(menu)) {
      const now = fresh.find((one) => one.href === link.href);
      if (now) link.replaceChildren(...document.importNode(now, true).childNodes);
    }
  }
}
window.kontorRenumber = renumber; // the list of the inbox takes them along (inbox.js)

// replaceViewAndMenu puts in the view, the title, the numbers of the menu and
// what asks by itself: the sign and the strips of a scan, so that their
// scripts, run again, start over. The open search, an open menu and the focus
// outside stay.
function replaceViewAndMenu(next) {
  document.title = next.title;
  renumber(next);
  for (const script of next.querySelectorAll("#view script, .scan-strip script")) script.remove();
  // The focus on what is replaced goes to what takes its place.
  const replaced = () => [...document.querySelectorAll("[data-activity-sign], body > .scan-strip :is(a, button)")];
  const had = replaced().indexOf(document.activeElement);
  const sign = next.querySelector("[data-activity-sign]");
  if (sign) document.querySelector("[data-activity-sign]")?.replaceWith(document.importNode(sign, true));
  for (const strip of document.querySelectorAll("body > .scan-strip")) strip.remove();
  for (const strip of next.querySelectorAll("body > .scan-strip")) document.getElementById("view").before(document.importNode(strip, true));
  const view = document.importNode(next.getElementById("view"), true);
  view.tabIndex = -1; // for the focus, if its control is gone
  document.getElementById("view").replaceWith(view);
  if (had >= 0) replaced()[had]?.focus({ preventScroll: true });
}

function run(src, into) {
  return new Promise((done) => {
    const script = document.createElement("script");
    script.src = src;
    script.async = false; // one after the other, as with defer
    script.onload = script.onerror = done;
    into.append(script);
  });
}

// fold has Kante see a page with its folds and charts. Loaded late, it waits
// for an event that is long over; loaded before, it must not start twice.
async function fold(view) {
  if (window.Kante) return window.Kante.folds(view);
  await run(KANTE, document.head);
  document.dispatchEvent(new Event("DOMContentLoaded"));
}

// absolute writes out what a page names relative to its address.
function absolute(next, url) {
  for (const link of next.querySelectorAll("a[href]")) link.setAttribute("href", new URL(link.getAttribute("href"), url).href);
  for (const form of next.querySelectorAll("form")) form.setAttribute("action", new URL(form.getAttribute("action") || url, url).href);
  for (const button of next.querySelectorAll("[formaction]")) button.setAttribute("formaction", new URL(button.getAttribute("formaction"), url).href);
}

// follows says whether a click on the link is ours.
function follows(event, link) {
  if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return false;
  if ((link.target && link.target !== "_self") || link.hasAttribute("download")) return false;
  const url = new URL(link.href);
  if (url.origin !== location.origin || url.pathname.startsWith("/static/")) return false;
  // A jump within the page is the browser's.
  return !(link.getAttribute("href").includes("#") && path(url) === here());
}

// On window, so that the scripts of the page come first.
addEventListener("click", (event) => {
  if (player.hidden || event.defaultPrevented) return;
  const link = event.target.closest("a[href]");
  if (!link || !follows(event, link)) return;
  event.preventDefault();
  const url = new URL(link.href);
  visit(url, { keep: url.href === location.href });
});

addEventListener("submit", (event) => {
  if (player.hidden || event.defaultPrevented) return;
  const form = event.target;
  const button = event.submitter;
  const said = (name) => button?.getAttribute("form" + name) ?? form.getAttribute(name) ?? "";
  const method = said("method").toLowerCase() || "get";
  const url = new URL(said("action") || location.href, location.href);
  // Uploads, signing out, other sites and new windows stay the browser's.
  if (said("enctype") === "multipart/form-data" || !["get", "post"].includes(method)) return;
  if (!["", "_self"].includes(said("target")) || url.origin !== location.origin || url.pathname === player.dataset.signout) return;
  event.preventDefault();

  // As a browser sends a form: line ends of a text are CR LF.
  const fields = new URLSearchParams();
  for (const [name, value] of new FormData(form, button)) fields.append(name, String(value).replace(LINE_END, "\r\n"));
  if (method === "get") {
    url.search = fields;
    return visit(url, {});
  }
  // A second click while the form is under way does nothing.
  if (sent.has(form)) return;
  sent.add(form);
  visit(url, { body: fields }).finally(() => sent.delete(form));
});

addEventListener("popstate", (event) => {
  const id = event.state?.kontor;
  if (!swapped && id === undefined) return;
  // A jump within the page shown: the browser scrolls by itself.
  if (id === undefined && here() === shown) return;
  if (id === entry) return scrollTo(0, scrollPositions.get(entry) ?? scrollY);
  scrollPositions.set(entry, scrollY);
  entry = id ?? newId();
  if (player.hidden) return location.reload();
  visit(new URL(location.href), { pop: true });
});

addEventListener("pagehide", () => { history.scrollRestoration = "auto"; });
