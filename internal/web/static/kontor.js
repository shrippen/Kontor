// While a scan runs, ask the server how far it is every two seconds and
// move the bar; when it is done, offer to reload the page (A-06).
(function () {
  const strip = document.querySelector("[data-scan]");
  if (!strip) return;
  const track = strip.querySelector(".progress-bar");
  const bar = track.querySelector("i");
  const text = strip.querySelector("[data-scan-text]");
  const lang = document.documentElement.lang;

  async function look() {
    const res = await fetch("/stand", { cache: "no-store" });
    if (!res.ok) return;
    const state = await res.json();
    track.classList.toggle("is-indeterminate", state.running && !state.total);
    if (!state.running) {
      text.textContent = strip.dataset.done;
      bar.style.setProperty("--p", "100%");
      strip.querySelector("[data-scan-reload]").hidden = false;
      return;
    }
    const p = state.total ? Math.floor(state.read * 100 / state.total) : 0;
    bar.style.setProperty("--p", p + "%");
    if (state.total) text.textContent = strip.dataset.of.replace("%r", state.read.toLocaleString(lang)).replace("%t", state.total.toLocaleString(lang));
    setTimeout(look, 2000);
  }
  setTimeout(look, 2000);
})();
