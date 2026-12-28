// The list of the inbox renews itself in place (A-06, E-06): when the stamp of
// /eingang/stand differs, the page is fetched and its parts are swapped. Open
// folders, the place on the page and the focus stay; what was typed or ticked
// is not taken away, a link offers to renew then. A line says what got done.
(function () {
  const view = document.querySelector("[data-inbox]");
  if (!view) return;
  const BUSY_MS = 2000, IDLE_MS = 10000;
  const UPLOADED_MS = 5 * 60 * 1000; // a new folder is listed only once it is quiet
  const said = view.querySelector("[data-inbox-said]");
  const stale = view.querySelector("[data-inbox-stale]");
  const uploaded = new URL(location.href).searchParams.get("hochgeladen") === "done" ? Date.now() : 0;
  const working = ["preview", "store", "busy"];

  // rows is what the list shows of a page: folder ─► title and what goes on.
  const rows = (root) => new Map([...root.querySelectorAll("[data-row]")].map((li) =>
    [li.dataset.row, { title: li.querySelector(".title").textContent, doing: li.dataset.doing }]));
  let seen = rows(view);

  // verdict is the sentence for a row that was so and is now, or none.
  function verdict(was, is) {
    if (working.includes(is)) return "";
    if (was === "store") return is === undefined || is === "stored" ? "stored" : "storeFailed";
    if (is === undefined) return "";
    if (was === "preview") return is === "planned" || is === "stored" ? "previewDone" : "previewFailed";
    if (was === "" && is === "planned") return "previewDone";
    return was !== "stored" && is === "stored" ? "stored" : "";
  }

  // news are the sentences for what happened between two looks.
  function news(now) {
    const out = [];
    const tell = (key, row) => key && out.push(view.dataset[key].replace("%s", () => row.title));
    for (const [folder, was] of seen) tell(verdict(was.doing, now.get(folder)?.doing), was);
    for (const [folder, row] of now) tell(seen.has(folder) ? "" : "new", row);
    return out;
  }

  function say(sentences) {
    if (!sentences.length) return;
    const line = said.firstElementChild ?? said.appendChild(Object.assign(document.createElement("p"), { className: "callout" }));
    line.textContent = [line.textContent, ...sentences.map((s) => s + ".")].filter(Boolean).join(" ");
  }

  // What was said stays until the owner does something.
  for (const name of ["click", "change", "submit"]) {
    view.addEventListener(name, (event) => { if (event.isTrusted) said.replaceChildren(); });
  }

  const busy = () => [...seen.values()].some((row) => working.includes(row.doing)) || Date.now() - uploaded < UPLOADED_MS;
  const lost = () => {
    const note = view.querySelector("[data-inbox-lost]");
    note.classList.add("callout-warn");
    note.hidden = false;
  };

  window.kontorLive.poll({
    view,
    url: "/eingang/stand" + location.search,
    every: () => (busy() ? BUSY_MS : IDLE_MS),
    lost,
    see: async (state) => {
      if (state.stamp === view.dataset.inbox) {
        stale.hidden = true;
        return;
      }
      const res = await fetch(location.href, { cache: "no-store", redirect: "error" });
      if (!res.ok) throw new Error(res.status);
      const next = new DOMParser().parseFromString(await res.text(), "text/html").querySelector("[data-inbox]");
      if (!next || !view.isConnected) throw new Error("no list");
      const now = rows(next);
      say(news(now));
      seen = now;

      const edited = window.kontorInPlace.edited(view);
      stale.hidden = !edited;
      if (!edited) window.kontorInPlace.apply(view, next);
    },
  });
})();
