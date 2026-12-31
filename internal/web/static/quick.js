// The search from anywhere: Ctrl+K (Cmd+K on a Mac) or the button in the head
// open a box over the page. Its hits are links, so that opening one goes the
// way every link goes, and what plays goes on (swap.js).
//
//	typing ─► GET /suche?teil=…&q=… ─► list; arrows mark one, Enter clicks it
//
// The box belongs to the page and is swapped with it; what listens here stays.
const MAC = /Mac|iPhone|iPad/.test(navigator.platform);
const PART = "/suche?teil=1&q=";

const box = () => document.getElementById("quick");
const input = () => document.getElementById("quick-q");
const options = () => [...document.querySelectorAll("#quick-list [role=option]")];

let asking = null; // aborts the request under way
let asked = Promise.resolve(); // settles once the latest text is answered

function open() {
  const dialog = box();
  if (!dialog) return false;
  if (!dialog.open) {
    forget();
    input().value = "";
    show("", "");
    dialog.showModal();
  }
  input().focus();
  input().select();
  return true;
}

// forget drops the request under way: its answer is for a box that is gone.
function forget() {
  asking?.abort();
  asked = Promise.resolve();
}

// show puts hits in the list, marks the first and says how many there are.
function show(hits, said) {
  document.querySelector("#quick [data-quick-out]").hidden = true;
  const list = document.getElementById("quick-list");
  list.innerHTML = hits; // the server's own page, every name in it escaped
  options().forEach((option, i) => { option.id = "quick-" + i; });
  input().setAttribute("aria-expanded", String(options().length > 0));
  document.getElementById("quick-said").textContent = list.querySelector("template")?.dataset.said ?? said;
  mark(options()[0]);
}

function mark(chosen) {
  for (const option of options()) option.setAttribute("aria-selected", String(option === chosen));
  if (!chosen) return input().removeAttribute("aria-activedescendant");
  input().setAttribute("aria-activedescendant", chosen.id);
  chosen.scrollIntoView({ block: "nearest" });
}

// signedOut takes the hits away and leads to the sign-in.
function signedOut() {
  show("", "");
  document.querySelector("#quick [data-quick-out]").hidden = false;
}

const marked = () => options().find((option) => option.getAttribute("aria-selected") === "true");

// ask fetches the hits for text. An older request is aborted, so that its
// answer never replaces a newer one.
async function ask(text) {
  asking?.abort();
  asking = new AbortController();
  const signal = asking.signal;
  // Read here: live.js comes after this script.
  const { get, SIGNED_OUT } = window.kontorLive;
  try {
    const hits = await (await get(PART + encodeURIComponent(text), signal)).text();
    if (!signal.aborted) show(hits, "");
  } catch (e) {
    if (signal.aborted) return;
    if (e === SIGNED_OUT) signedOut();
    else show("", box().dataset.lost);
  }
}

function step(by) {
  const all = options();
  if (!all.length) return;
  const at = all.indexOf(marked());
  mark(all[(at + by + all.length) % all.length]);
}

addEventListener("keydown", (event) => {
  const command = MAC ? event.metaKey : event.ctrlKey;
  if (!command || event.altKey || event.shiftKey || event.key.toLowerCase() !== "k") return;
  if (open()) event.preventDefault();
});

document.addEventListener("keydown", async (event) => {
  if (event.target !== input() || event.isComposing) return;
  if (event.key === "ArrowDown") step(1);
  else if (event.key === "ArrowUp") step(-1);
  else if (event.key !== "Enter") return;
  event.preventDefault();
  if (event.key !== "Enter") return;
  const request = asking;
  await asked; // Enter right after typing means the hit for all of it
  if (!request?.signal.aborted) marked()?.click(); // not after Esc or more typing
});

document.addEventListener("input", (event) => {
  if (event.target === input()) asked = ask(input().value);
});

// "close" does not bubble: caught on its way down.
document.addEventListener("close", (event) => {
  // It comes late: not for a box opened again meanwhile.
  if (event.target === box() && !box().open) forget();
}, true);

document.addEventListener("click", (event) => {
  // With a key held, or not the main button, a link is the browser's: a new tab
  // or window, and the box stays.
  const plain = event.button === 0 && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey;
  if (event.target.closest("[data-quick]")) {
    if (plain && open()) event.preventDefault(); // else the link leads to the page
    return;
  }
  if (event.target.closest("[data-quick-close]")) return box().close();
  // A hit: the box goes, the link is followed.
  if (plain && event.target.closest("#quick a[href]")) box().close();
});
