// The announcement of the inbox (said.js). It floats over the page: it leaves
// as the owner does something, a tap on it included, and by itself unless the
// pointer or the focus is on it.
(function () {
  const SHOWN_MS = 6000;

  // announcement returns how to show: all that was gathered and, for screen
  // readers, only the new. cleared is called once it has left.
  function announcement(view, cleared) {
    const said = view.querySelector("[data-inbox-said]");
    const heard = view.querySelector("[data-inbox-heard]");
    let timer;

    function close() {
      clearTimeout(timer);
      cleared();
      said.hidden = true;
      said.firstElementChild.textContent = heard.textContent = "";
    }

    function closeLater() {
      clearTimeout(timer);
      timer = setTimeout(() => (said.matches(":hover, :focus-within") ? closeLater() : close()), SHOWN_MS);
    }

    for (const name of ["click", "change", "submit"]) {
      view.addEventListener(name, (event) => {
        if (event.isTrusted) close();
      });
    }

    return (all, fresh) => {
      said.firstElementChild.textContent = all;
      said.hidden = false;
      heard.textContent = fresh;
      closeLater();
    };
  }

  window.kontorToast = { announcement };
})();
