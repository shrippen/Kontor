// The keys of DESIGN.md: "/" goes to the search, J and K to the next and the
// previous album. In the inbox they go over every row, books too; 1 to 9
// choose a release for the album that has the focus, X or Space tick it, Enter
// opens its row and in an open one asks for its preview, Shift+Enter previews
// the ticked ones. P pauses what plays and plays it again. help.js lists the
// keys on "?". Nothing here stores or
// deletes. Only Enter loads the page anew, as its button does; the others stay
// on it: a draft or an upload would be lost. An album is an element with
// data-item, in the inbox with its folder in it.

// What the keys do with a row of the inbox.
window.kontorRow = (function () {
  const LAST = "kontor-last-item"; // the album whose preview was asked for

  function choose(row, n) {
    const list = row.querySelector("select[name=release]");
    if (!list || n > list.options.length) return false;
    Object.assign(list, { selectedIndex: n - 1 }).dataset.typed = "1";
    row.querySelector("details.actions").open = true; // the choice is seen
    return true;
  }

  function press(target) {
    if (!target) return false;
    target.click();
    return true;
  }

  // Opens a closed row; a book's has only the way to its page.
  function open(row) {
    const fold = row.querySelector("details.actions");
    if (!fold) return press(row.querySelector(".actions a"));
    if (fold.open) return preview(row);
    fold.open = true;
    return true;
  }

  // The page loads anew after it. A release chosen by the owner asks in its form.
  function preview(row) {
    const button = (row.querySelector("select[data-typed]")?.form || row).querySelector("[data-preview]");
    if (button) sessionStorage.setItem(LAST, row.dataset.item);
    return press(button);
  }

  // Shift+Enter previews the ticked ones; a button or a link keeps its Enter.
  function previewTicked(focus) {
    if (!focus.matches("body, #view, [data-item], input[name=pick]")) return false;
    if (!document.querySelector("input[name=pick]:checked")) return false;
    return press(document.querySelector("[data-preview-many]"));
  }

  // The keys of the row that has the focus, in it or on it.
  function onRow(row, key, shift) {
    if (/^[1-9]$/.test(key)) return choose(row, Number(key));
    if (key === "x") return press(row.querySelector("input[name=pick]"));
    // On a button or a link within the row Space and Enter are that one's.
    if (document.activeElement !== row) return false;
    // Space ticks the marked row instead of scrolling.
    if (key === " " && !shift) return press(row.querySelector("input[name=pick]"));
    return key === "enter" ? open(row) : false;
  }

  return { LAST, press, previewTicked, onRow };
})();

(function () {
  const { LAST, press, previewTicked, onRow } = window.kontorRow;
  // Those in a closed fold take no focus: they are passed over.
  const items = () => [...document.querySelectorAll("[data-item]")].filter((item) => !item.closest("details:not([open])"));

  // here is the place of the album that has the focus, also when that is in
  // a row below it (its plan, its damaged files); -1 for none.
  function here(all) {
    const focus = document.activeElement;
    return all.indexOf(focus.closest("[data-item]"));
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

  function act(event) {
    const key = event.key.toLowerCase();
    if (key === "/") return search();
    if (key === "j") return go(1);
    if (key === "k") return go(-1);
    if (key === "p") return press(document.querySelector("#player:not([hidden]) [data-do=toggle]"));
    if (key === "enter" && event.shiftKey && previewTicked(document.activeElement)) return true;

    const row = document.activeElement.closest("[data-item]");
    return row ? onRow(row, key, event.shiftKey) : false;
  }

  const last = sessionStorage.getItem(LAST);
  sessionStorage.removeItem(LAST);
  if (last) show(items().find((item) => item.dataset.item === last));

  // A release chosen in the list counts as one chosen by digit.
  document.addEventListener("change", (event) => {
    if (event.target.matches("select[name=release]")) event.target.dataset.typed = "1";
  }, { signal: window.pageSignal });

  document.addEventListener("keydown", (event) => {
    if (event.ctrlKey || event.metaKey || event.altKey || event.isComposing || event.target.closest("dialog[open]")) return;
    if (event.target.matches("input:not([type=checkbox]):not([type=range]), textarea, select, [contenteditable]")) return;
    if (act(event)) event.preventDefault();
  }, { signal: window.pageSignal });
})();
