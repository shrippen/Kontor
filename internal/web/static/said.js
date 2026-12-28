// What the inbox says got done between two looks (inbox.js): a note over the
// page, and for screen readers only what is new. From three folders of a kind
// on their number stands for their names.
(function () {
  const COUNTED = 3;
  const working = ["preview", "store", "busy"];

  // rows is what the list shows of a page: folder ─► title and what goes on.
  const rows = (root) => new Map([...root.querySelectorAll("[data-row]")].map((li) =>
    [li.dataset.row, { title: li.querySelector(".title").textContent, doing: li.dataset.doing }]));

  // verdict is the kind of sentence for a row that was so and is now, or "".
  function verdict(was, is) {
    if (working.includes(is)) return "";
    if (was === "store") return is === undefined || is === "stored" ? "stored" : "storeFailed";
    if (is === undefined) return "";
    if (was === "preview") return is === "planned" || is === "stored" ? "previewDone" : "previewFailed";
    if (was === "" && is === "planned") return "previewDone";
    return was !== "stored" && is === "stored" ? "stored" : "";
  }

  // news are what happened between two looks, as [kind, folder, title].
  function news(was, now) {
    const out = [];
    for (const [folder, row] of was) out.push([verdict(row.doing, now.get(folder)?.doing), folder, row.title]);
    for (const [folder, row] of now) out.push([was.has(folder) ? "" : "new", folder, row.title]);
    return out.filter(([kind]) => kind);
  }

  // sentences says what was gathered: kind ─► folder ─► title.
  function sentences(view, gathered) {
    const fill = (key, value) => view.dataset[key].replace("%s", () => value) + ".";
    return [...gathered].flatMap(([kind, titles]) =>
      titles.size >= COUNTED ? [fill(kind + "Many", titles.size)] : [...titles.values()].map((title) => fill(kind, title))).join(" ");
  }

  function gather(into, events) {
    for (const [kind, folder, title] of events) {
      if (!into.has(kind)) into.set(kind, new Map());
      into.get(kind).set(folder, title);
    }
    return into;
  }

  // watch compares each look at the list with the one before. What was said
  // stays until the owner does something.
  function watch(view) {
    const said = view.querySelector("[data-inbox-said]");
    const heard = view.querySelector("[data-inbox-heard]");
    const told = new Map();
    let seen = rows(view);

    for (const name of ["click", "change", "submit"]) {
      view.addEventListener(name, (event) => {
        if (!event.isTrusted) return;
        told.clear();
        said.hidden = true;
        said.textContent = heard.textContent = "";
      });
    }

    return {
      busy: () => [...seen.values()].some((row) => working.includes(row.doing)),
      tell(next) {
        const now = rows(next);
        const events = news(seen, now);
        seen = now;
        if (!events.length) return;
        said.textContent = sentences(view, gather(told, events));
        said.hidden = false;
        heard.textContent = sentences(view, gather(new Map(), events));
      },
    };
  }

  window.kontorSaid = { watch };
})();
