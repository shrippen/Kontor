// A form with data-typing searches while its field is typed in: the page is
// fetched as Enter would load it, and only the parts marked data-part (and
// #filter) are swapped, so that field, cursor and text stay. The address is
// replaced, not added: Back leaves the page, not letter by letter. Without
// scripts Enter sends the form.
//
//	typing ─ pause ─► GET /bibliothek?q=… ─► parts swapped, address replaced
//	                        └─ failed: told (live-notes), asked again
(function () {
  const FOCUSABLE = "a[href], button";

  // The filters and the head have the same controls whatever is typed, genres in
  // another order: there word and place tell them; in the list what a control is.
  function keep(view, parts) {
    const active = document.activeElement;
    const part = parts.find((one) => one.contains(active));
    if (!part) return () => {};
    if (part.dataset.part !== "list") {
      const place = [...part.querySelectorAll(FOCUSABLE)].indexOf(active);
      const word = (one) => one?.firstChild?.textContent.toLowerCase(); // the most frequent spelling may change
      const name = word(active);
      return () => {
        const all = [...part.querySelectorAll(FOCUSABLE)];
        const same = word(all[place]) === name ? all[place] : all.find((one) => word(one) === name);
        (same ?? all[place])?.focus({ preventScroll: true });
      };
    }
    const nature = window.kontorFocus.nature(active);
    view.tabIndex = -1; // where the focus goes if the control is gone
    return () => window.kontorFocus.refocus(view, { el: active, row: "", nature });
  }

  // apply puts the parts of next into the page. Links of the looks are only
  // readdressed: sofort.js listens to them.
  function apply(view, form, next) {
    const parts = [...view.querySelectorAll("[data-part], #filter")];
    const giveBack = keep(view, parts);
    for (const part of parts) {
      const same = part.id ? `#${part.id}` : `[data-part="${part.dataset.part}"]`;
      const open = part.querySelector("details")?.open;
      part.replaceChildren(...next.querySelector(same).childNodes);
      if (open) part.querySelector("details")?.setAttribute("open", "");
    }
    const looks = next.querySelectorAll("form[data-typing] .seg a");
    form.querySelectorAll(".seg a").forEach((a, i) => a.setAttribute("href", looks[i].getAttribute("href")));
    giveBack();
  }

  // address is where the form would lead; an empty search is left out.
  function address(form, box) {
    const url = new URL(form.action);
    const fields = new URLSearchParams(new FormData(form));
    if (!box.value) fields.delete(box.name);
    url.search = fields;
    return url;
  }

  // fetched is the page of url, or what went wrong.
  async function fetched(url, signal) {
    try {
      const res = await window.kontorLive.get(url, signal);
      const page = new DOMParser().parseFromString(await res.text(), "text/html");
      return page.querySelector("form[data-typing]") ? { page } : { wrong: "lost" };
    } catch (e) {
      return { wrong: e === window.kontorLive.SIGNED_OUT ? "out" : "lost" };
    }
  }

  // told shows what went wrong: "lost", "out", or "" for nothing.
  function told(view, wrong) {
    for (const name of ["lost", "out"]) view.querySelector(`[data-live-${name}]`).hidden = name !== wrong;
  }

  // lock keeps "all" from being picked while the list is for another text.
  function lock(view, other) {
    for (const button of view.querySelectorAll('button[name="alle"]')) button.disabled = other;
  }

  window.kontorTyped = { apply, address, fetched, told, lock };
})();

// What leaves a list being typed in before the answer comes back to the text
// as typed: a pick, a filter, and a link of the head such as that which starts
// picking. Not data-untyped: it shows all that is picked, without a search.
(function () {
  // carry readdresses the form of a pick, for another text than listed to the
  // top of its list; false for other forms.
  function carry(picking, box, listed) {
    const action = new URL(picking.getAttribute("action"), location.href);
    if (action.pathname !== "/auswahl") return false;
    if (box.value) action.searchParams.set(box.name, box.value);
    else action.searchParams.delete(box.name);
    if (box.value !== listed) {
      action.searchParams.delete("seite");
      picking.querySelector("[name=stelle]")?.remove();
    }
    picking.setAttribute("action", action.pathname + action.search);
    return true;
  }

  // readdress does so for a link back to this list, once the text is another
  // than listed; false for other links.
  function readdress(link, form, box, listed) {
    const url = new URL(link.href);
    if (box.value === listed || url.pathname !== new URL(form.action).pathname) return false;
    if (box.value) url.searchParams.set(box.name, box.value);
    else url.searchParams.delete(box.name);
    url.searchParams.delete("seite");
    link.setAttribute("href", url.pathname + url.search);
    return true;
  }

  // takeAlong listens on view, so before swap.js reads the address. It calls
  // left, as the search has to go on if leaving fails.
  function takeAlong(view, form, box, listed, left) {
    view.addEventListener("submit", (event) => {
      if (!event.defaultPrevented && carry(event.target, box, listed())) left();
    }, { signal: window.pageSignal });
    view.addEventListener("click", (event) => {
      const link = event.target.closest('[data-part="head"] a[href], #filter a[href]:not([data-untyped] a)');
      if (link && readdress(link, form, box, listed())) left();
    }, { signal: window.pageSignal });
  }

  window.kontorTyped.takeAlong = takeAlong;
})();

(function () {
  const PAUSE = 300;
  const form = document.querySelector("form[data-typing]");
  const box = form?.querySelector("input[type=search]");
  if (!box) return;
  const view = document.getElementById("view");
  const { backoff } = window.kontorLive;

  let listed = box.defaultValue; // the text of what is shown
  window.kontorTyped.settled = () => box.value === listed; // for pick.js
  let here = location.href; // the address of this page
  let timer = 0, failed = 0, asking = null; // asking aborts the request under way

  // stop drops what is waited for: its answer is for an older text or page.
  function stop() {
    clearTimeout(timer);
    asking?.abort();
  }

  // search shows what the text finds; false if that could not be fetched,
  // which it then tries again, ever more seldom.
  async function search() {
    stop();
    const text = box.value;
    if (text === listed) {
      window.kontorTyped.told(view, "");
      return true;
    }
    asking = new AbortController();
    const { signal } = asking;
    const url = window.kontorTyped.address(form, box);

    const { page, wrong } = await window.kontorTyped.fetched(url, signal);
    // Back may have left the page, with its content not yet swapped.
    if (signal.aborted || !form.isConnected || location.href !== here) return true;
    if (wrong) {
      window.kontorTyped.told(view, wrong);
      timer = setTimeout(search, backoff(++failed));
      return false;
    }

    window.kontorTyped.apply(view, form, page);
    listed = text;
    failed = 0;
    window.kontorTyped.told(view, "");
    history.replaceState(history.state, "", url);
    here = location.href;
    return true;
  }

  box.addEventListener("input", () => {
    stop();
    window.kontorTyped.lock(view, box.value !== listed);
    failed = 0;
    timer = setTimeout(search, PAUSE);
  });

  // Enter searches at once and in place; if that fails, as without scripts.
  box.addEventListener("keydown", async (event) => {
    if (event.key !== "Enter" || event.isComposing) return;
    event.preventDefault();
    if (!(await search())) form.requestSubmit();
  });

  // What leaves before the answer takes the text along.
  window.kontorTyped.takeAlong(view, form, box, () => listed, () => {
    stop();
    timer = setTimeout(search, backoff(1));
  });

  form.addEventListener("submit", stop);
  addEventListener("popstate", stop, { signal: window.pageSignal });
  window.pageSignal?.addEventListener("abort", stop);

  // Typed before this script had come, as into a page just swapped in.
  if (box.value !== listed) {
    window.kontorTyped.lock(view, true);
    search();
  }
})();
