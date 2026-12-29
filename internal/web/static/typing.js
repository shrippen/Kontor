// A form with data-typing searches while its field is typed in: the page is
// fetched as Enter would load it, and only the parts marked data-part (and
// #filter) are swapped, so that field, cursor and text stay. The address is
// replaced, not added: Back leaves the page, not letter by letter. Without
// scripts Enter sends the form.
//
//	typing ─ pause ─► GET /bibliothek?q=… ─► parts swapped, address replaced
(function () {
  const PAUSE = 300;
  const form = document.querySelector("form[data-typing]");
  const box = form?.querySelector("input[type=search]");
  if (!box) return;
  const view = document.getElementById("view");
  let listed = box.defaultValue; // the text of what is shown
  let timer = 0;
  let asking = null; // aborts the request under way
  // stop drops what is waited for: its answer is for an older text.
  function stop() {
    clearTimeout(timer);
    asking?.abort();
  }

  // address is where the form would lead; an empty search is left out.
  function address() {
    const url = new URL(form.action);
    const fields = new URLSearchParams(new FormData(form));
    if (!box.value) fields.delete(box.name);
    url.search = fields;
    return url;
  }

  // search shows what the text finds; false if that could not be fetched.
  async function search() {
    stop();
    const text = box.value;
    if (text === listed) return true;
    asking = new AbortController();
    const { signal } = asking;
    const url = address();

    let next;
    try {
      const res = await fetch(url, { signal, cache: "no-store" });
      next = new DOMParser().parseFromString(await res.text(), "text/html");
      if (!res.ok || !next.querySelector("form[data-typing]")) return false;
    } catch (e) {
      return signal.aborted;
    }
    if (signal.aborted || !form.isConnected) return true;

    apply(next);
    listed = text;
    history.replaceState(history.state, "", url);
    return true;
  }

  // apply puts the parts of next into the page. Links of the looks are only
  // readdressed: sofort.js listens to them.
  function apply(next) {
    const parts = [...view.querySelectorAll("[data-part], #filter")];
    const active = document.activeElement;
    const held = parts.some((part) => part.contains(active)) && { el: active, row: "", nature: window.kontorFocus.nature(active) };

    for (const part of parts) {
      const same = part.id ? `#${part.id}` : `[data-part="${part.dataset.part}"]`;
      part.replaceChildren(...next.querySelector(same).childNodes);
    }
    const looks = next.querySelectorAll("form[data-typing] .seg a");
    form.querySelectorAll(".seg a").forEach((a, i) => a.setAttribute("href", looks[i].getAttribute("href")));
    if (held) window.kontorFocus.refocus(view, held);
  }

  box.addEventListener("input", () => {
    stop();
    timer = setTimeout(search, PAUSE);
  });

  // Enter searches at once and in place; if that fails, as without scripts.
  box.addEventListener("keydown", async (event) => {
    if (event.key !== "Enter" || event.isComposing) return;
    event.preventDefault();
    if (!(await search())) form.requestSubmit();
  });

  form.addEventListener("submit", stop);
  window.pageSignal?.addEventListener("abort", stop);
})();
