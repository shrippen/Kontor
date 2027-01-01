// While a download, search or sign-in runs, ask every two seconds: move the
// bars, and reload once the page would look different. Not under a form
// being filled in: then a link offers it.
(function () {
  const view = document.querySelector("[data-live]");
  if (!view) return;
  const lang = document.documentElement.lang;
  let typed = false;
  view.addEventListener("input", () => { typed = true; });

  function move(at) {
    const box = view.querySelector('[data-download="' + at.id + '"]');
    if (!box || !at.total) return;
    const track = box.querySelector(".progress-bar");
    track.classList.remove("is-indeterminate");
    track.querySelector("i").style.setProperty("--p", Math.floor(at.done * 100 / at.total) + "%");
    box.querySelector("[data-download-text]").textContent =
      view.dataset.of.replace("%d", at.done.toLocaleString(lang)).replace("%t", at.total.toLocaleString(lang));
  }

  const offer = () => { view.querySelector("[data-live-reload]").hidden = false; };
  window.kontorLive.poll({
    view,
    url: view.dataset.liveUrl || "/nachschub/stand",
    see: (state) => {
      state.running?.forEach(move); // the page of the plugins names none
      if (state.stamp === view.dataset.live) return true;
      // A click or a form comes first.
      if (document.getElementById("view").hasAttribute("aria-busy")) return true;
      if (typed) offer();
      else (window.kontorReload ?? (() => location.reload()))();
      return false;
    },
  });
})();
