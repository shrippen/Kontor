// The keys of DESIGN.md: "/" goes to the search, J and K to the next and the
// previous album. In the inbox 1 to 9 choose a release for the album that has
// the focus, X ticks it, Enter asks for its preview. Nothing here stores or
// deletes. An album is an element with data-item.
(function () {
  const items = () => [...document.querySelectorAll("[data-item]")];

  function go(step) {
    const all = items();
    const at = all.indexOf(document.activeElement.closest("[data-item]"));
    const next = all[at < 0 ? 0 : at + step];
    if (!next) return false;
    next.focus();
    next.scrollIntoView({ block: "nearest" });
    return true;
  }

  function search() {
    const box = document.querySelector("input[type=search]");
    if (!box) {
      location.href = "/bibliothek";
      return true;
    }
    box.focus();
    box.select();
    return true;
  }

  function choose(row, n) {
    const list = row.querySelector("select[name=release]");
    if (!list || n > list.options.length) return false;
    list.selectedIndex = n - 1;
    return true;
  }

  // click presses what a row has for a key, if it has it.
  function click(row, what) {
    const target = row.querySelector(what);
    if (!target) return false;
    target.click();
    return true;
  }

  function act(event) {
    const key = event.key.toLowerCase();
    if (key === "/") return search();
    if (key === "j") return go(1);
    if (key === "k") return go(-1);

    const row = document.activeElement.closest("tr[data-item]");
    if (!row) return false;
    if (/^[1-9]$/.test(key)) return choose(row, Number(key));
    if (key === "x") return click(row, "input[name=pick]");
    // On a button or a link within the row Enter is that one's.
    if (key === "enter" && document.activeElement === row) return click(row, "[data-preview]");
    return false;
  }

  document.addEventListener("keydown", (event) => {
    if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
    if (event.target.matches("input:not([type=checkbox]), textarea, select, [contenteditable]")) return;
    if (act(event)) event.preventDefault();
  });
})();
