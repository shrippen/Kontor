// The bar at the lower edge that plays the tracks of a page, one after the
// other until the last. A page offers them as JSON in data-queue of its "play
// all" button; data-play of a button is the place of a track in it. Without
// scripts the buttons stay hidden. Nothing is told to Navidrome.
const bar = document.getElementById("player");
const audio = new Audio();
const STORED = "kontor-player"; // what a reload shows again, paused
const RESTART_S = 3; // "back" later than this starts the track anew
const CUT_S = 5; // a converted track that ends this much early broke off
// The inside of the bar; the labels come from the frame in the page.
const icon = (name) => `<span class="media-icon" data-icon="${name}"></span>`;
bar.innerHTML = `
  <a class="player-title" data-title href="/"></a>
  <div class="btn-row">
    <button type="button" class="btn btn-sm btn-icon" data-do="back">${icon("back")}</button>
    <button type="button" class="btn btn-accent btn-sm btn-icon" data-do="toggle" aria-keyshortcuts="p" title="P">${icon("play")}<span class="media-icon" data-icon="pause" hidden></span></button>
    <button type="button" class="btn btn-sm btn-icon" data-do="next">${icon("next")}</button>
  </div>
  <div class="range"><div class="range-row"><input type="range" min="0" step="1" value="0"><output class="range-out" aria-live="off"></output></div></div>
  <button type="button" class="btn btn-quiet btn-sm btn-icon player-close" data-do="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg></button>
  <span class="sub" role="status" data-status></span>
  <span class="sr-only" role="status" data-said></span>`;

const title = bar.querySelector("[data-title]");
const slider = bar.querySelector("input[type=range]");
const time = bar.querySelector("output");
const status = bar.querySelector("[data-status]");
const button = (name) => bar.querySelector(`[data-do="${name}"]`);

slider.setAttribute("aria-label", bar.dataset.sayPlace);
button("back").setAttribute("aria-label", bar.dataset.sayBack);
button("toggle").setAttribute("aria-label", bar.dataset.sayPlay);
button("next").setAttribute("aria-label", bar.dataset.sayNext);
button("close").setAttribute("aria-label", bar.dataset.sayClose);

let queue = null; // see web/sounds.go
let at = 0; // the track of the queue
let offset = 0; // where a converted stream starts in its track
let resume = 0; // where to start a track that is not loaded yet
let loaded = false;
let sliding = false;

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
  offset = track().converted ? from : 0;
  audio.src = source(from);
  if (!track().converted && from) audio.currentTime = from;
  loaded = true;
  resume = from;
  if (play) audio.play().catch(() => {}); // "error" or a newer load tell
  paint();
}

function play() {
  if (!loaded) return load(resume, true);
  if (audio.ended) return load(0, true);
  audio.play().catch(() => {});
}

function toggle() {
  if (loaded && !audio.paused) return audio.pause();
  play();
}

function go(to, run) {
  at = to;
  load(0, run);
  describe();
}

function back() {
  if (position() > RESTART_S || at === 0) return seek(0);
  go(at - 1, !loaded || !audio.paused);
}

function next() {
  if (at + 1 < queue.tracks.length) go(at + 1, !loaded || !audio.paused);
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
  button("next").disabled = at + 1 >= queue.tracks.length;
  mark(running);
}

// sign has a button show "pause" while its track plays, else "play".
function sign(b, running) {
  b.querySelector("[data-icon=play]").hidden = running;
  b.querySelector("[data-icon=pause]").hidden = !running;
}

// mark shows on the page which track is on: its row and button.
function mark(running) {
  const all = document.querySelector("[data-queue]");
  const mine = all && queue && JSON.parse(all.dataset.queue).link === queue.link;
  for (const b of document.querySelectorAll("[data-play]")) {
    const on = mine && Number(b.dataset.play) === at;
    b.classList.toggle("btn-accent", on);
    b.classList.toggle("btn-quiet", !on);
    sign(b, on && running);
    b.setAttribute("aria-label", (on && running ? bar.dataset.pauseOf : bar.dataset.playOf).replace("%s", b.dataset.title));
    if (on) b.closest("tr").setAttribute("aria-current", "true");
    else b.closest("tr").removeAttribute("aria-current");
  }
}

// describe names the track in the bar and to the system's media keys.
function describe() {
  title.textContent = track().title;
  title.href = queue.link;
  title.title = `${track().title} · ${queue.album}`;
  if (!("mediaSession" in navigator)) return;
  navigator.mediaSession.metadata = new MediaMetadata({
    title: track().title, artist: queue.artist, album: queue.album,
    artwork: [{ src: new URL(queue.cover, location.href).href }],
  });
}

function open(list, from, run) {
  queue = list;
  bar.hidden = false;
  at = from;
  size();
  go(from, run);
}

function close() {
  audio.pause();
  audio.removeAttribute("src");
  audio.load(); // ends the request, and with it a conversion
  queue = null;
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
  const where = position();
  let res;
  try {
    res = await fetch(source(0), { method: "HEAD", redirect: "manual", cache: "no-store" });
  } catch (e) {
    return say(bar.dataset.failed);
  }
  if (!queue || t !== track()) return;
  if (res.type === "opaqueredirect") return say(bar.dataset.signedout);
  if (res.status === 404) return say(bar.dataset.gone);
  if (res.status === 503) return say(bar.dataset.busy);
  if (!res.ok || t.converted) return say(bar.dataset.failed);
  t.converted = t.forced = true;
  load(where, true);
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
  for (const b of document.querySelectorAll("[data-queue], [data-play]")) b.hidden = false;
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
  if (at + 1 < queue.tracks.length) return go(at + 1, true);
  paint();
});

slider.addEventListener("input", () => { sliding = true; paint(); });
slider.addEventListener("change", () => { sliding = false; seek(Number(slider.value)); });
button("toggle").addEventListener("click", toggle);
button("back").addEventListener("click", back);
button("next").addEventListener("click", next);
button("close").addEventListener("click", close);
new ResizeObserver(() => { if (!bar.hidden) size(); else document.documentElement.style.removeProperty("--player-h"); }).observe(bar);

document.addEventListener("click", (event) => {
  const all = event.target.closest("[data-queue]");
  if (all) return open(JSON.parse(all.dataset.queue), 0, true);
  const one = event.target.closest("[data-play]");
  if (!one) return;
  const list = JSON.parse(document.querySelector("[data-queue]").dataset.queue);
  const n = Number(one.dataset.play);
  if (queue && queue.link === list.link && at === n) return toggle();
  open(list, n, true);
});

// Signing out forgets what was played.
addEventListener("submit", (event) => {
  // The action may be written in full (absolute in swap.js).
  if (new URL(event.target.getAttribute("action") ?? "", location.href).pathname === bar.dataset.signout) close();
});

if ("mediaSession" in navigator) {
  const act = {
    play, pause: () => audio.pause(), previoustrack: back, nexttrack: next, stop: close,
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
  describe();
  paint();
}

restore();
