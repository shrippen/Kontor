// The keys of DESIGN.md: "/" goes to the search, J and K to the next and the
// previous album. In the inbox 1 to 9 choose a release for the album that has
// the focus, X ticks it, Enter asks for its preview. Nothing here stores or
// deletes. Only Enter loads the page anew, as its button does; the others stay
// on it: a draft or an upload would be lost. An album is an element with
// data-item, in the inbox with its folder in it.
(function () {
  const LAST = "kontor-last-item"; // the album whose preview was asked for
  const items = () => [...document.querySelectorAll("[data-item]")];

  // here is the place of the album that has the focus, also when that is in
  // a row below it (its plan, its damaged files); -1 for none.
  function here(all) {
    const focus = document.activeElement;
    const rows = focus.closest("tbody");
    if (!rows) return all.indexOf(focus.closest("[data-item]"));
    return all.findLastIndex((item) => item.contains(focus) || rows.contains(item) && item.compareDocumentPosition(focus) & Node.DOCUMENT_POSITION_FOLLOWING);
  }

  function go(step) {
    const all = items();
    const at = here(all);
    return show(all[at < 0 ? 0 : at + step]);
  }

  function show(next) {
    if (!next) return false;
    next.focus();
    next.scrollIntoView({ block: "nearest" });
    return true;
  }

  function search() {
    const box = document.querySelector("input[type=search]");
    if (!box) return false;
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

  function press(target) {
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
    if (key === "x") return press(row.querySelector("input[name=pick]"));
    // On a button or a link within the row Enter is that one's.
    if (key === "enter" && document.activeElement === row) return preview(row);
    return false;
  }

  // The page loads anew after it; the album then gets the focus back.
  function preview(row) {
    const button = row.querySelector("[data-preview]");
    if (button) sessionStorage.setItem(LAST, row.dataset.item);
    return press(button);
  }

  const last = sessionStorage.getItem(LAST);
  sessionStorage.removeItem(LAST);
  if (last) show(items().find((item) => item.dataset.item === last));

  document.addEventListener("keydown", (event) => {
    if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
    if (event.target.matches("input:not([type=checkbox]), textarea, select, [contenteditable]")) return;
    if (act(event)) event.preventDefault();
  });
})();
