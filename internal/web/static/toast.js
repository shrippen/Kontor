// The announcement of the inbox (said.js). It floats over the page: it leaves
// as the owner does something, a tap on it included, and by itself unless the
// pointer or the focus is on it. Tapped, it is out of sight but takes clicks a
// moment longer, so that a double tap does not reach what lies below.
(function () {
  const SHOWN_MS = 6000;
  const TAKES_TAPS_MS = 500;

  // announcement returns how to show: all that was gathered and, for screen
  // readers, only the new. cleared is called once it has left.
  function announcement(view, cleared) {
    const said = view.querySelector("[data-inbox-said]");
    const heard = view.querySelector("[data-inbox-heard]");
    let timer;

    function remove() {
      said.hidden = true;
      delete said.dataset.leaving;
      said.firstElementChild.textContent = "";
    }

    function forget() {
      clearTimeout(timer);
      cleared();
      heard.textContent = "";
    }

    function close() {
      forget();
      remove();
    }

    // leave keeps the area of a tapped note; the focus does not stay on what
    // cannot be seen.
    function leave() {
      forget();
      if (said.contains(document.activeElement)) {
        document.activeElement.blur();
      }
      said.dataset.leaving = "";
      timer = setTimeout(remove, TAKES_TAPS_MS);
    }

    function closeLater() {
      clearTimeout(timer);
      timer = setTimeout(() => (said.matches(":hover, :focus-within") ? closeLater() : close()), SHOWN_MS);
    }

    for (const name of ["click", "change", "submit"]) {
      view.addEventListener(name, (event) => {
        if (!event.isTrusted) {
          return;
        }
        if (said.contains(event.target)) {
          leave();
        } else {
          close();
        }
      });
    }

    return (all, fresh) => {
      delete said.dataset.leaving;
      said.firstElementChild.textContent = all;
      said.hidden = false;
      heard.textContent = fresh;
      closeLater();
    };
  }

  window.kontorToast = { announcement };
})();
