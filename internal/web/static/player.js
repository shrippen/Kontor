// The bar at the lower edge that plays the tracks of a page, one after the
// other until the last. A page offers them as JSON in data-queue of its "play
// all" button; data-play of a button is the place of a track in it, data-cue a
// time in the track data-track (a lyric line, a chapter). A list of its own
// (data-sounds) has its own queue; data-load fetches one. Tracks of one "group"
// are versions of a title: from one to another the place is kept. Without
// scripts the buttons stay hidden. Nothing is told to Navidrome. The loudness is
// kept in this browser, past the end of what played.
const bar = document.getElementById("player");
const audio = new Audio();
const STORED = "kontor-player"; // what a reload shows again, paused
const DRAFTS = "kontor-lyrics:"; // unsaved lyrics of liedtext.js
const LOUDNESS = "kontor-volume"; // {level: 1 to 100, muted}
const FULL = 100; // of the slider; audio.volume goes to 1
const RESTART_S = 3; // "back" later than this starts the track anew
const CUT_S = 5; // a converted track that ends this much early broke off
const CUE_SLACK_S = 0.05; // a seek lands this close before its cue
// The server reads the files of a list one after the other, up to 5 s each.
const LIST_MS = 120000;
const UNAVAILABLE = "503"; // as get() of live.js names it
// The inside of the bar; the labels come from the frame in the page.
const icon = (name) => `<span class="media-icon" data-icon="${name}"></span>`;
bar.innerHTML = `
  <a class="player-now" data-now href="/"><span class="cover-art is-row" data-cover hidden><img alt=""></span><span><b data-title></b><small data-artist></small></span></a>
  <div class="btn-row">
    <button type="button" class="btn btn-sm btn-icon" data-do="back">${icon("back")}</button>
    <button type="button" class="btn btn-accent btn-sm btn-icon" data-do="toggle" aria-keyshortcuts="p" title="P">${icon("play")}<span class="media-icon" data-icon="pause" hidden></span></button>
    <button type="button" class="btn btn-sm btn-icon" data-do="next">${icon("next")}</button>
  </div>
  <div class="range"><div class="range-row"><input type="range" min="0" step="1" value="0"><output class="range-out" aria-live="off"></output></div></div>
  <div class="player-volume">
    <button type="button" class="btn btn-quiet btn-sm btn-icon" data-do="mute" aria-pressed="false" aria-keyshortcuts="m" title="M">${icon("volume")}<span class="media-icon" data-icon="muted" hidden></span></button>
    <div class="range"><input type="range" min="0" max="${FULL}" step="1" data-volume></div>
  </div>
  <button type="button" class="btn btn-quiet btn-sm btn-icon player-close" data-do="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg></button>
  <span class="sub" role="status" data-status></span>
  <span class="sr-only" role="status" data-said></span>`;

const title = bar.querySelector("[data-title]");
const artist = bar.querySelector("[data-artist]");
const link = bar.querySelector("[data-now]");
const cover = bar.querySelector("[data-cover]");
const picture = cover.querySelector("img");
const knob = bar.querySelector("[data-volume]");
const slider = bar.querySelector("input[type=range]");
const time = bar.querySelector("output");
const status = bar.querySelector("[data-status]");
const button = (name) => bar.querySelector(`[data-do="${name}"]`);

slider.setAttribute("aria-label", bar.dataset.sayPlace);
button("back").setAttribute("aria-label", bar.dataset.sayBack);
button("toggle").setAttribute("aria-label", bar.dataset.sayPlay);
button("next").setAttribute("aria-label", bar.dataset.sayNext);
button("close").setAttribute("aria-label", bar.dataset.sayClose);
button("mute").setAttribute("aria-label", bar.dataset.sayMute);
knob.setAttribute("aria-label", bar.dataset.sayVolume);

let queue = null; // see web/sounds.go
let at = 0; // the track of the queue
let offset = 0; // where a converted stream starts in its track
let resume = 0; // where to start a track that is not loaded yet
let loaded = false;
let sliding = false;
let loads = 0; // how often a track was loaded: an answer for an earlier one is late
let wanted = false; // it is to play; play() on a file that failed leaves audio.paused

const track = () => queue.tracks[at];
const length = () => track().length;
const position = () => (loaded ? offset + audio.currentTime : resume);

function clock(seconds) {
  const s = Math.floor(seconds);
  const h = Math.floor(s / 3600);
  const rest = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(Math.floor(s / 60) % 60).padStart(2, "0")}:${rest}` : `${Math.floor(s / 60)}:${rest}`;
}

function source(from) {
  const t = track();
  const url = new URL(t.src, location.href);
  if (t.forced) url.searchParams.set("um", "1");
  if (t.converted && from) url.searchParams.set("ab", from.toFixed(1));
  return url.href;
}

// load starts the track at a place in it, playing or not.
function load(from, play) {
  status.textContent = "";
  loads++;
  offset = track().converted ? from : 0;
  audio.src = source(from);
  // Set for 0 too: a browser may carry the start set for the file before over.
  audio.currentTime = track().converted ? 0 : from;
  loaded = true;
  resume = from;
  wanted = play;
  if (play) audio.play().catch(() => {}); // "error" or a newer load tell
  paint();
}

// beside is the track the next title in a direction starts with, else -1: the
// version heard now, if that title has versions.
function beside(step) {
  const now = track();
  const same = (t) => now.group && t.group === now.group;
  let i = at + step;
  while (queue.tracks[i] && same(queue.tracks[i])) i += step;
  const found = queue.tracks[i];
  if (!found) return -1;
  if (!found.group) return i;
  const match = queue.tracks.findIndex((t) => t.group === found.group && t.version === now.version);
  return match < 0 ? i : match;
}

function play() {
  wanted = true;
  if (!loaded) return load(resume, true);
  if (audio.ended) return load(0, true);
  audio.play().catch(() => {});
}

function toggle() {
  if (loaded && !audio.paused) return pause();
  play();
}

function pause() {
  wanted = false;
  audio.pause();
}

function go(to, run, from = 0) {
  at = to;
  load(Math.max(0, Math.min(from, length() - 1)), run);
}

function back() {
  const to = beside(-1);
  if (position() > RESTART_S || to < 0) return seek(0);
  go(to, !loaded || !audio.paused);
}

function next() {
  const to = beside(1);
  if (to >= 0) go(to, !loaded || !audio.paused);
}

function seek(to) {
  if (!loaded) resume = to;
  else if (track().converted) return load(to, !audio.paused);
  else audio.currentTime = to;
  paint();
}

// paint shows where the track is.
function paint() {
  const now = Math.min(position(), length());
  slider.max = Math.floor(length());
  if (!sliding) slider.value = Math.floor(now);
  const shown = sliding ? Number(slider.value) : now;
  time.textContent = `${clock(shown)} / ${clock(length())}`;
  slider.setAttribute("aria-valuetext", bar.dataset.of.replace("%1", clock(shown)).replace("%2", clock(length())));
  const running = loaded && !audio.paused && !audio.ended;
  button("toggle").setAttribute("aria-label", running ? bar.dataset.sayPause : bar.dataset.sayPlay);
  sign(button("toggle"), running);
  describe();
  button("next").disabled = beside(1) < 0;
  mark(running);
}

// sign has a button show "pause" while its track plays, else "play".
function sign(b, running) {
  b.querySelector("[data-icon=play]").hidden = running;
  b.querySelector("[data-icon=pause]").hidden = !running;
}

const parsed = new WeakMap(); // data-queue button ─► its queue
const keyOf = (list) => list.key ?? list.link;

// queueOf is the queue a button of the page plays from: that of its list,
// else that of the page.
function queueOf(el) {
  const box = el.closest("[data-sounds]");
  const all = box ? box.querySelector("[data-queue]")
    : [...document.querySelectorAll("[data-queue]")].find((q) => !q.closest("[data-sounds]"));
  if (!all) return null;
  if (!parsed.has(all)) parsed.set(all, JSON.parse(all.dataset.queue));
  return parsed.get(all);
}

// placeOf is where the queue has the track a list of the page has at n, told by
// its file: a list of the same key may have another order, or other files (a
// pair searched anew). -1 if it is not in the queue.
function placeOf(list, n) {
  if (!queue || !list || keyOf(list) !== keyOf(queue)) return -1;
  const src = list.tracks[n]?.src;
  return queue.tracks.findIndex((t) => t.src === src);
}

function current(el, on) {
  if (!el) return;
  if (on) el.setAttribute("aria-current", "true");
  else el.removeAttribute("aria-current");
}

// show has the button of a track or chapter tell whether it is on and what a
// click does. One with a text (data-pause-text) says it there, too.
function show(b, on, running) {
  const text = b.querySelector("[data-text]");
  b.classList.toggle("btn-accent", on);
  b.classList.toggle(text ? "btn-outline" : "btn-quiet", !on);
  sign(b, running);
  if (text) text.textContent = running ? b.dataset.pauseText : b.dataset.playText;
  else b.setAttribute("aria-label", (running ? bar.dataset.pauseOf : bar.dataset.playOf).replace("%s", b.dataset.title));
}

// mark shows on the page which track is on, its row and button, and which
// place in it was passed last.
function mark(running) {
  const rows = new Map(); // row ─► one of its buttons is on
  for (const b of document.querySelectorAll("[data-play]")) {
    const on = placeOf(queueOf(b), Number(b.dataset.play)) === at;
    show(b, on, on && running);
    const row = b.closest("tr, li");
    rows.set(row, rows.get(row) || on);
  }
  for (const [row, on] of rows) current(row, on);
  cue(running);
}

// Of the places data-cue names, a chapter has a button that says what it does.
const isChapter = (el) => el.dataset.title !== undefined;

let line = null; // the lyric line that is on

function cue(running) {
  const cues = [...document.querySelectorAll("[data-cue]")];
  const now = queue ? position() + CUE_SLACK_S : 0;
  let on = null;
  let file = -1;
  for (const c of cues) {
    const n = placeOf(queueOf(c), Number(c.dataset.track));
    if (n >= 0 && (n < at || (n === at && Number(c.dataset.cue) <= now))) [on, file] = [c, n];
  }
  // A chapter runs on into the next file, a line of lyrics does not.
  if (on && !isChapter(on) && file !== at) on = null;
  for (const c of cues) {
    current(c.closest("tr") ?? c, c === on);
    if (isChapter(c)) show(c, c === on, c === on && running);
  }
  follow(on?.closest(".lyrics") ? on : null);
}

// follow scrolls to the line that is on, but only while the one before was in
// view: who has scrolled away stays there.
function follow(next) {
  if (next === line) return;
  const before = line;
  line = next;
  if (!next || !before?.isConnected || !inView(before)) return;
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (!inView(next)) next.scrollIntoView({ block: "center", behavior: still ? "auto" : "smooth" });
}

function inView(el) {
  const box = el.getBoundingClientRect();
  // The bar stands above the menu of a phone: its edge, not its height.
  return box.top >= 0 && box.bottom <= bar.getBoundingClientRect().top;
}

// heading is what the bar calls what is heard: of a book the chapter and the
// book, else the track.
function heading() {
  const t = track();
  if (!t.chapters) return t.version ? `${t.title} · ${t.version}` : t.title;
  const now = position() + CUE_SLACK_S;
  const chapter = t.chapters.findLast((c) => c.at <= now) ?? t.chapters[0];
  return `${chapter.title} · ${queue.album}`;
}

let described = null; // what the bar was last given

// describe names what is heard in the bar and to the system's media keys.
function describe() {
  const name = heading();
  const by = track().artist || queue.artist;
  const art = track().cover || queue.cover;
  const now = JSON.stringify([name, queue.link, queue.album, queue.artist, queue.cover, by, art]);
  if (now === described) return;
  described = now;
  title.textContent = name;
  artist.textContent = by;
  face(art);
  link.href = queue.link;
  link.title = track().chapters ? name : `${name} · ${queue.album}`;
  if (!("mediaSession" in navigator)) return;
  navigator.mediaSession.metadata = new MediaMetadata({
    title: name, artist: by, album: queue.album,
    artwork: art ? [{ src: new URL(art, location.href).href }] : [],
  });
}

// face shows a cover once it has come: without one nothing stands there.
function face(address) {
  if (address === (picture.getAttribute("src") ?? "")) return;
  cover.hidden = true;
  if (address) picture.src = address;
  else picture.removeAttribute("src");
}

// The loudness: muted it keeps the level it had. A phone sets it itself and
// shows no control: what was kept on a wider page does not count there. A narrow
// window of a computer goes on as loud as it was.
const phone = matchMedia("(max-width: 640px) and (pointer: coarse)");
const HEARD = 10; // the level at least that a sound turned down to nothing comes back to
let loudness = keptLoudness();

function keptLoudness() {
  try {
    const { level, muted } = JSON.parse(localStorage.getItem(LOUDNESS));
    if (level >= 1 && level <= FULL) return { level, muted: muted === true };
  } catch {} // none kept, not readable, or no storage
  return { level: FULL, muted: false };
}

function tune({ level, muted } = loudness) {
  audio.volume = phone.matches ? 1 : level / FULL;
  audio.muted = muted && !phone.matches;
  knob.value = muted ? 0 : level;
  button("mute").setAttribute("aria-pressed", muted);
  button("mute").querySelector("[data-icon=volume]").hidden = muted;
  button("mute").querySelector("[data-icon=muted]").hidden = !muted;
}

function keepLoudness(level, muted) {
  loudness = { level, muted };
  tune();
  try { localStorage.setItem(LOUDNESS, JSON.stringify(loudness)); } catch {} // it holds until the page goes
}

function open(list, n, run, from = 0) {
  queue = list;
  bar.hidden = false;
  at = n;
  size();
  go(n, run, from);
}

function close() {
  audio.pause();
  audio.removeAttribute("src");
  audio.load(); // ends the request, and with it a conversion
  queue = null;
  described = null;
  loaded = false;
  bar.hidden = true;
  sessionStorage.removeItem(STORED);
  if ("mediaSession" in navigator) navigator.mediaSession.metadata = null;
  document.getElementById("view").focus({ preventScroll: true });
  mark(false);
}

// explain finds out why a track does not play: the audio element does not
// say. A format the browser cannot play is asked for once more, converted.
async function explain() {
  const t = track();
  const asked = loads;
  let res;
  try {
    const signal = AbortSignal.timeout(window.kontorLive.ANSWER_MS);
    res = await fetch(source(0), { method: "HEAD", redirect: "manual", cache: "no-store", signal });
  } catch (e) { /* said below */ }
  if (!queue || t !== track() || loads !== asked) return;
  if (!res) return say(bar.dataset.failed);
  if (res.type === "opaqueredirect") return say(bar.dataset.signedout);
  if (res.status === 404) return say(bar.dataset.gone);
  if (res.status === 503) return say(bar.dataset.busy);
  if (!res.ok || t.converted) return say(bar.dataset.failed);
  // Meanwhile another place may have been chosen, or pause.
  const where = position();
  t.converted = t.forced = true;
  load(where, wanted);
}

function say(why) {
  resume = position();
  loaded = false;
  status.textContent = why;
  paint();
}

// size keeps the page and its own bars clear of this one.
function size() {
  document.documentElement.style.setProperty("--player-h", bar.offsetHeight + "px");
}

function save() {
  if (queue) sessionStorage.setItem(STORED, JSON.stringify({ queue, at, time: position() }));
}

// offer shows the buttons of a page; without this script they are no use.
function offer() {
  for (const b of document.querySelectorAll("[data-queue], [data-play], [data-cue], [data-load]")) b.hidden = false;
  // On a phone the button of a track takes the place of its number.
  for (const n of document.querySelectorAll("[data-number]:has(+[data-play])")) n.classList.add("sr-only-sm");
  if (queue) paint();
}

audio.addEventListener("timeupdate", () => { if (queue && loaded) { paint(); save(); } });
for (const name of ["play", "pause"]) audio.addEventListener(name, () => { if (queue) { paint(); save(); } });
audio.addEventListener("error", () => { if (queue && audio.getAttribute("src")) explain(); });
audio.addEventListener("ended", () => {
  if (!queue) return;
  if (track().converted && position() < length() - CUT_S) return say(bar.dataset.failed);
  const to = beside(1);
  if (to >= 0) return go(to, true);
  paint();
});

picture.addEventListener("load", () => { cover.hidden = false; });
picture.addEventListener("error", () => { cover.hidden = true; });
// Heard while it is dragged, kept once let go.
knob.addEventListener("input", () => {
  const level = Number(knob.value);
  tune({ level, muted: level === 0 });
});
knob.addEventListener("change", () => {
  const level = Number(knob.value);
  keepLoudness(level || Math.max(loudness.level, HEARD), level === 0);
});
phone.addEventListener("change", () => tune());
button("mute").addEventListener("click", () => {
  if (!phone.matches) keepLoudness(loudness.level, !loudness.muted);
});
tune();
slider.addEventListener("input", () => { sliding = true; paint(); });
slider.addEventListener("change", () => { sliding = false; seek(Number(slider.value)); });
button("toggle").addEventListener("click", toggle);
button("back").addEventListener("click", back);
button("next").addEventListener("click", next);
button("close").addEventListener("click", close);
new ResizeObserver(() => { if (!bar.hidden) size(); else document.documentElement.style.removeProperty("--player-h"); }).observe(bar);

// playOne plays the track of a button, or pauses it; another version of the
// title heard goes on at the same place.
function playOne(list, n) {
  if (placeOf(list, n) === at) return toggle();
  const group = list.tracks[n].group;
  // The place is kept only if what is heard is another version in this list.
  const beside = queue && keyOf(queue) === keyOf(list) && list.tracks.some((t) => t.src === track().src);
  open(list, n, true, beside && group && track().group === group ? position() : 0);
}

function playFrom(list, n, seconds) {
  if (placeOf(list, n) !== at) return open(list, n, true, seconds);
  seek(seconds);
  play();
}

// fetchList puts the list a button names below it, and the focus into it. Only
// a short word is said, not the whole list.
async function fetchList(from) {
  const loader = from.closest("[data-loader]");
  const into = loader.querySelector("[data-loaded]");
  const note = loader.querySelector("[data-note]");
  const live = window.kontorLive;
  from.disabled = true;
  let text;
  try {
    text = await (await live.get(from.dataset.load, undefined, LIST_MS)).text();
  } catch (e) {
    into.textContent = note.textContent = refusal(e, live);
    return;
  } finally {
    from.disabled = false;
  }
  into.innerHTML = text; // our own template, escaped there
  from.parentElement.hidden = true;
  // What it replaces: the same list without buttons.
  const plain = from.closest("section")?.querySelector("[data-plain]");
  if (plain) plain.hidden = true;
  offer();
  const first = into.querySelector("table button") ?? into.querySelector("button");
  note.textContent = first ? bar.dataset.listed : into.textContent.trim();
  first?.focus();
}

// refusal says why a list did not come, by what get() of live.js threw.
function refusal(error, { SIGNED_OUT, GONE }) {
  if (error === SIGNED_OUT) return bar.dataset.signedout;
  if (error === GONE) return bar.dataset.gone;
  // No answer, or half of one: the time limit (Firefox calls it AbortError
  // once the headers are there), or fetch's error for a broken line.
  if (["TimeoutError", "AbortError"].includes(error.name) || error instanceof TypeError) return bar.dataset.unlisted;
  return error.message === UNAVAILABLE ? bar.dataset.busy : bar.dataset.failed;
}

document.addEventListener("click", (event) => {
  const b = event.target.closest("[data-queue], [data-play], [data-cue], [data-load]");
  if (!b) return;
  if (b.dataset.load) return fetchList(b);
  const list = queueOf(b);
  if (!list) return;
  if (b.dataset.queue) return open(list, 0, true);
  if (b.dataset.play) return playOne(list, Number(b.dataset.play));
  if (isChapter(b) && b.classList.contains("btn-accent")) return toggle();
  playFrom(list, Number(b.dataset.track), Number(b.dataset.cue));
});

// What the page may ask: which file is on, and where.
window.kontorHeard = () => queue && { src: track().src, at: position() };

// Signing out forgets what was played and what was not saved.
addEventListener("submit", (event) => {
  // The action may be written in full (absolute in swap.js).
  if (new URL(event.target.getAttribute("action") ?? "", location.href).pathname !== bar.dataset.signout) return;
  close();
  for (const key of Object.keys(sessionStorage)) {
    if (key.startsWith(DRAFTS)) sessionStorage.removeItem(key);
  }
});

if ("mediaSession" in navigator) {
  const act = {
    play, pause, previoustrack: back, nexttrack: next, stop: close,
    seekto: (details) => seek(details.seekTime),
  };
  for (const [name, run] of Object.entries(act)) {
    navigator.mediaSession.setActionHandler(name, (details) => { if (queue) run(details); });
  }
}

// After a load and after each swap of the page.
addEventListener("pageshow", offer);
addEventListener("pagehide", save);
offer();

// restore shows again, paused, what played before the page was loaded anew.
function restore() {
  const stored = sessionStorage.getItem(STORED);
  if (!stored) {
    return;
  }
  const was = JSON.parse(stored);
  queue = was.queue;
  at = was.at;
  resume = was.time;
  bar.hidden = false;
  size();
  paint();
}

restore();
