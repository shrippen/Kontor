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

  async function look() {
    if (!view.isConnected) return; // another page was swapped in
    let state;
    try {
      const res = await fetch("/nachschub/stand", { cache: "no-store", redirect: "error" });
      if (!res.ok) throw new Error(res.status);
      state = await res.json();
    } catch (e) {
      view.querySelector("[data-live-reload]").hidden = false;
      return;
    }
    if (!view.isConnected) return;
    state.running.forEach(move);
    if (state.stamp !== view.dataset.live) {
      if (!typed) { (window.kontorReload ?? (() => location.reload()))(); return; }
      view.querySelector("[data-live-reload]").hidden = false;
      return;
    }
    setTimeout(look, 2000);
  }
  setTimeout(look, 2000);
})();
