// While a scan runs, ask the server how far it is every two seconds and
// move the bar; when it is done, offer to reload the page (A-06). A scan
// that failed says why; when the server cannot be asked (signed out,
// restarted), the strip says so instead of standing still.
document.querySelectorAll("[data-scan]").forEach(function (strip) {
  if (strip.dataset.asked) return; // two strips bring this script twice
  strip.dataset.asked = "1";
  const track = strip.querySelector(".progress-bar");
  const bar = track.querySelector("i");
  const text = strip.querySelector("[data-scan-text]");
  const reload = strip.querySelector("[data-scan-reload]");
  const lang = document.documentElement.lang;

  // Where the result of a run is shown; "" for the strip of a scan of the
  // library, which only offers it.
  const link = reload.getAttribute("href");
  const result = reload.matches("a") ? link : location.href;

  let timer, asking = false, over = false;

  // Every end of the asking comes here: the sign asks by itself again.
  function stop(message, tier) {
    over = true;
    track.classList.remove("is-indeterminate");
    text.textContent = message;
    reload.hidden = false;
    if (tier) bar.dataset.tier = tier;
    dispatchEvent(new Event("kontor:stopped"));
  }

  // The run is over: nothing is left to stop.
  function end(message, tier) {
    for (const el of strip.querySelectorAll("form, button:not([data-scan-reload])")) el.hidden = true;
    stop(message, tier);
  }

  async function ask() {
    const res = await fetch(strip.dataset.scan, { cache: "no-store", redirect: "error" });
    if (!res.ok) throw new Error(res.status);
    return res.json();
  }

  // Nothing is asked in a hidden tab; back in it, at once.
  async function look() {
    clearTimeout(timer);
    // Not connected: another page was swapped in.
    if (over || asking || document.hidden || !strip.isConnected) return;
    asking = true;
    let state;
    try {
      state = await ask();
    } catch (e) {
      stop(strip.dataset.lost, "yellow");
      return;
    } finally {
      asking = false;
    }
    if (!strip.isConnected) return; // the reader went on meanwhile
    // The sign in the header takes its numbers from here (activity.js).
    if (state.activity) dispatchEvent(new CustomEvent("kontor:stand", { detail: state }));
    if (state.err) {
      end(strip.dataset.failed.replace("%s", function () { return state.err; }), "red");
      return;
    }
    if (!state.running) {
      bar.style.setProperty("--p", "100%");
      end(strip.dataset.done);
      // The result comes by itself; over what was typed, the button offers it.
      if (result) await window.kontorRenew.renewFrom(result, strip.closest("#view"));
      return;
    }
    track.classList.toggle("is-indeterminate", !state.total);
    const p = state.total ? Math.floor(state.read * 100 / state.total) : 0;
    bar.style.setProperty("--p", p + "%");
    if (state.total) text.textContent = strip.dataset.of.replace("%r", function () { return state.read.toLocaleString(lang); }).replace("%t", function () { return state.total.toLocaleString(lang); });
    timer = setTimeout(look, 2000);
  }
  document.addEventListener("visibilitychange", look, { signal: window.pageSignal });
  timer = setTimeout(look, 2000);
});

// The button of a list of ticks says how many are picked; without this script it
// keeps its plain words. After "back" the browser puts the ticks back only after
// this script has run, so it counts once the page is shown, and until then keeps
// the plain words.
document.querySelectorAll("button[data-count]").forEach(function (button) {
  if (button.dataset.counting) return; // the script comes with each list
  button.dataset.counting = "1";
  const form = button.form;
  function count() {
    button.textContent = button.dataset.count.replace("%s", function () { return form.querySelectorAll('input[name="buch"]:checked').length; });
  }
  form.addEventListener("change", count);
  addEventListener("pageshow", function () {
    count();
    setTimeout(count); // should the ticks come back later still
  }, { signal: window.pageSignal });
  if (performance.getEntriesByType("navigation")[0]?.type !== "back_forward") count();
});
