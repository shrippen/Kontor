// A choice in a list of a form with data-now sends the form at once. Without
// scripts the form has a button for it.
(function () {
  const LAST = "kontor-last-choice"; // the list that sent the form
  const lists = document.querySelectorAll("form[data-now] select");

  for (const list of lists) {
    list.addEventListener("change", () => {
      sessionStorage.setItem(LAST, list.name);
      list.form.requestSubmit();
    });
  }

  // The other look takes along what is typed and not sent yet.
  for (const link of document.querySelectorAll("form[data-now] .seg a")) {
    link.addEventListener("click", () => {
      const typed = link.closest("form").querySelector('input[type="search"]');
      const url = new URL(link.href);
      if (typed.value) url.searchParams.set(typed.name, typed.value);
      else url.searchParams.delete(typed.name);
      link.href = url.href;
    });
  }

  // The new page has the focus where the old one had it, so that the arrow
  // keys go on.
  const last = sessionStorage.getItem(LAST);
  sessionStorage.removeItem(LAST);
  for (const list of lists) {
    if (list.name === last) list.focus({ preventScroll: true });
  }

  // "Back" shows a page as it was left: with the next choice, not its own.
  window.addEventListener("pageshow", (event) => {
    if (!event.persisted) return;
    sessionStorage.removeItem(LAST);
    for (const list of lists) {
      list.selectedIndex = Math.max(0, [...list.options].findIndex((option) => option.defaultSelected));
    }
  }, { signal: window.pageSignal });
})();
