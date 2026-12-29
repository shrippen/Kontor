// The list of the keys: "?" or the button in the head open it, on every page.
// It is a dialog of the page: Esc closes it, and the browser gives the focus
// back. What of it works on this page is told by kontor.css.
const WRITING = "input:not([type=checkbox]):not([type=range]), textarea, select, [contenteditable]";

function open() {
  const dialog = document.getElementById("keys");
  if (!dialog || dialog.open) return false;
  dialog.showModal();
  return true;
}

document.addEventListener("keydown", (event) => {
  if (event.key !== "?" || event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
  if (event.target.closest("dialog[open]") || event.target.matches(WRITING)) return;
  if (open()) event.preventDefault();
});

document.addEventListener("click", (event) => {
  if (event.target.closest("[data-help-close]")) return document.getElementById("keys").close();
  if (event.target.closest("[data-help]") && open()) event.preventDefault();
});
