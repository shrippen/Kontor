// Asking the server for the path builder (pathbuilder.js).
//
// The page names blocks and rules by their place, so the rules in hand, the
// controls shown and the textarea have to agree. One thing at a time sees to
// that:
//
//	shown ─ typing in a field ──────► typed ────► answer, in the background ─► shown
//	  └──── any other change ───────► changing ─► answer ───────────────────► shown
//	  └──── the text typed ─────────► reading ──► answer ───────────────────► shown
//	                                                └─ none ─► "once more", or the text
//
// Typing changes one value and no place, so it may go on meanwhile. Changing and
// reading, the builder is locked and takes nothing. While a change is not in
// the textarea (typed, changing), nobody can write there and the page is not
// swapped (data-unsaved, kontorLive.dirty).

window.kontorPath = {}; // loaded first: a swapped page starts anew

// ---- the page: what is shown of the answer
(function () {
  // shown puts back what was open.
  function shown(builder) {
    const { root, open, adding, asText } = builder;
    for (const rule of root.querySelectorAll("[data-rule]")) {
      const r = rule.dataset.rule;
      const text = asText.has(Number(r));
      rule.querySelector('[data-view="blocks"]').hidden = text;
      rule.querySelector('[data-view="text"]').hidden = !text;
      rule.querySelector('[data-act="mode"]').setAttribute("aria-checked", String(text));
      for (const line of rule.querySelectorAll("[data-line]")) {
        const at = r + "-" + line.dataset.line;
        for (const panel of line.querySelectorAll(".pb-settings")) panel.hidden = open !== at + "-" + panel.dataset.block;
        for (const chip of line.querySelectorAll(".path-blocks > [data-block]")) chip.setAttribute("aria-expanded", String(open === at + "-" + chip.dataset.block));
        line.querySelector(".pb-adder").hidden = adding !== at;
        line.querySelector(".pb-plus").setAttribute("aria-expanded", String(adding === at));
      }
    }
  }

  // refocus gives the focus to the control of key, or to the block it was of;
  // the cursor of a field goes to its end, or where it was (at).
  function refocus({ root, open, adding }, key, at) {
    const find = (k) => root.querySelector(`[data-key="${k}"]:not(:disabled)`);
    const el = find(key) ?? find("b-" + open) ?? find("plus-" + adding);
    el?.focus();
    if (el?.matches("[data-typed]")) el.setSelectionRange(...(at ?? [el.value.length, el.value.length]));
  }

  // swapLive replaces what is marked data-live, leaving the controls; false if
  // one of both has no rules to show.
  function swapLive(root, next) {
    if (!root.querySelector(".pb-grid") || !next.querySelector(".pb-grid")) return false;
    const blocks = (part) => part.closest(".path-blocks")?.querySelectorAll("[data-block]").length;
    for (const part of root.querySelectorAll("[data-live]")) {
      const fresh = next.querySelector(`[data-live="${part.dataset.live}"]`);
      // A line that lost a block names the others by another place.
      if (fresh && blocks(fresh) === blocks(part)) part.replaceChildren(...fresh.childNodes);
    }
    return true;
  }

  // take puts an answer into the page.
  function take(builder, reply, live, focus) {
    const { root, source } = builder;
    if (source.value !== reply.text) source.value = reply.text;
    const next = new DOMParser().parseFromString(reply.html, "text/html");
    root.querySelector("[data-lost-said]")?.remove();
    // The examples of the page show in the preview now.
    for (const card of document.querySelectorAll("[data-rules-card]")) card.hidden = true;
    root.hidden = false;

    if (live && swapLive(root, next)) {
      // The rules in hand are now those of the text, each in its place.
      builder.rules?.forEach((rule, i) => { rule.from = i; });
      builder.rules ??= reply.rules;
      return;
    }

    const had = focus === undefined && root.contains(document.activeElement) ? document.activeElement : null;
    const key = focus ?? had?.dataset.key;
    const at = had?.matches("[data-typed]") ? [had.selectionStart, had.selectionEnd] : undefined;
    builder.rules = reply.rules;
    builder.behind = false;
    root.replaceChildren(...next.body.childNodes);
    shown(builder);
    if (key) refocus(builder, key, at);
  }

  Object.assign(window.kontorPath, { shown, refocus, take });
})();

// ---- the note that no answer came
(function () {
  // why says what kept the answer away.
  function why(builder, error) {
    const { root } = builder;
    const waits = window.kontorPath.unsaved(builder);
    if (error === window.kontorLive.SIGNED_OUT) return waits ? root.dataset.outLost : root.dataset.out;
    return waits ? root.dataset.lost : root.dataset.away;
  }

  // lost says that no answer came, and offers to ask once more.
  function lost(builder, error) {
    const { root } = builder;
    // The button of the note takes the focus and goes with it: back to the field.
    if (root.contains(document.activeElement)) builder.focus ??= document.activeElement.dataset.key;
    root.hidden = false;
    root.querySelector("[data-lost-said]")?.remove();
    const said = document.createElement("div");
    said.className = "callout callout-warn stack";
    said.setAttribute("role", "alert");
    said.dataset.lostSaid = "";
    const text = document.createElement("p");
    text.textContent = why(builder, error);
    const button = document.createElement("button");
    Object.assign(button, { type: "button", className: "btn btn-outline", textContent: root.dataset.more });
    button.dataset.again = "";
    said.append(text, button);
    root.prepend(said);
  }

  window.kontorPath.lost = lost;
})();

// ---- the pointer: a new builder under a pressed button would lose its click
(function () {
  let up = Promise.resolve(), release = null;

  addEventListener("pointerdown", () => {
    if (!release) up = new Promise((done) => { release = done; });
  }, { capture: true, signal: window.pageSignal });
  // The click follows the release in the same task: wait for the next one.
  for (const name of ["pointerup", "pointercancel"]) {
    addEventListener(name, () => setTimeout(() => {
      release?.();
      release = null;
    }), { capture: true, signal: window.pageSignal });
  }

  window.kontorPath.released = () => up;
})();

// ---- the lock: a change the page does not show yet
(function () {
  const STATE = Object.freeze({
    SHOWN: "shown", // page, rules and text agree
    TYPED: "typed", // a field is typed in: not in the text yet
    CHANGING: "changing", // locked, a change is not in the text yet
    READING: "reading", // locked, the text counts and is being read
  });
  const locked = ({ state }) => state === STATE.CHANGING || state === STATE.READING;
  const unsaved = ({ state }) => state === STATE.TYPED || state === STATE.CHANGING;

  // tell shows the state to the page around and to the reader.
  function tell(builder) {
    const { root, source, failed } = builder;
    root.toggleAttribute("data-unsaved", unsaved(builder));
    root.toggleAttribute("data-locked", locked(builder));
    if (locked(builder) && !failed) root.setAttribute("aria-busy", "true");
    else root.removeAttribute("aria-busy");
    // Without an answer the text is the way left.
    source.readOnly = unsaved(builder) && !failed;
  }

  // retyped has the text count: a change still waiting is given up.
  function retyped(builder) {
    Object.assign(builder, { rules: null, open: "", adding: "", state: STATE.READING, focus: undefined });
    tell(builder);
  }

  // The keys that act on a control: characters, Enter, arrows, erasing, Escape.
  const ACTING = /^(.|Enter|Arrow[A-Za-z]+|Delete|Backspace|Escape)$/;

  // guard swallows what would act on the locked builder. Tab, F5 and shortcuts
  // stay the browser's; what they paste is refused as "beforeinput".
  function guard(builder, event) {
    if (!locked(builder) || event.target.closest("[data-again]")) return;
    const shortcut = event.ctrlKey || event.metaKey || event.altKey;
    if (event.type === "keydown" && (shortcut || !ACTING.test(event.key))) return;
    event.preventDefault();
    event.stopImmediatePropagation();
  }

  Object.assign(window.kontorPath, { STATE, locked, unsaved, tell, retyped, guard });
})();

// ---- the block in use: another place in the answer, if its line was typed in
(function () {
  // inUse is the "rule-line-block" that is open or gets the focus.
  function inUse({ rules, open }, focus) {
    return (rules && (open || focus?.match(/^[ab]-(\d+-\d+-\d+)/)?.[1])) || undefined;
  }

  // replaced notes the new place of the block and returns the key to focus.
  function replaced(builder, block, place, focus) {
    if (!block) return focus;
    const line = block.replace(/-\d+$/, "");
    const now = place < 0 ? "" : `${line}-${place}`;
    if (builder.open === block) builder.open = now;
    if (!/^[ab]-/.test(focus ?? "")) return focus;
    return now ? focus.replace(block, now) : "plus-" + line;
  }

  Object.assign(window.kontorPath, { inUse, replaced });
})();

// ---- asking the server
(function () {
  // fetched is the answer to what the rules, or else the text, give.
  async function fetched({ root, words, rules }, section, signal, block) {
    const body = new URLSearchParams({ modell: JSON.stringify({ words, section, rules, at: block?.split("-").map(Number) }) });
    const cancel = AbortSignal.any([signal, window.pageSignal].filter(Boolean));
    const res = await window.kontorLive.post(root.dataset.url, body, { cancel });
    if (!res.ok) throw new Error(res.status);
    return res.json();
  }

  window.kontorPath.fetched = fetched;
})();

// ---- when it is asked
(function () {
  const PAUSE = 300, RECOUNT_MS = 1000;
  const path = window.kontorPath;
  let timer = 0, asking = null; // asking aborts the request under way

  function stop() {
    clearTimeout(timer);
    asking?.abort();
  }

  // ask brings page, rules and text together. live: a field is typed in, which
  // stays as it is. True: done, false: no answer, undefined: outdated.
  async function ask(builder, live, focus) {
    stop();
    asking = new AbortController();
    const { signal } = asking, section = builder.source.value;
    const block = path.inUse(builder, focus);
    builder.failed = false;
    path.tell(builder);

    let reply;
    try {
      reply = await path.fetched(builder, section, signal, block);
    } catch (error) {
      if (signal.aborted || window.pageSignal?.aborted) return;
      builder.failed = true;
      path.tell(builder);
      path.lost(builder, error);
      return false;
    }
    await path.released();
    if (signal.aborted || !builder.root.isConnected) return;
    // Going back, the browser fills in what was typed, without an event.
    if (builder.source.value !== section) {
      path.retyped(builder);
      return ask(builder, false, focus);
    }
    // Rules the server could not change are shown as they are in the text.
    builder.refused = reply.refused;
    const whole = path.locked(builder) || reply.refused;
    // No focus is left: "once more" after a later change stays put.
    Object.assign(builder, { state: path.STATE.SHOWN, focus: undefined });
    path.tell(builder);
    if (!live || whole) focus = path.replaced(builder, block, reply.place, focus);
    path.take(builder, reply, live && !whole, focus);
    if (reply.counting) timer = setTimeout(ask, RECOUNT_MS, builder, true);
    return true;
  }

  // act sends a change that is more than typing.
  function act(builder, focus) {
    Object.assign(builder, { state: builder.rules === null ? path.STATE.READING : path.STATE.CHANGING, focus });
    return ask(builder, false, focus);
  }

  // view shows what was opened or closed; first with what was typed elsewhere.
  function view(builder, focus) {
    if (builder.behind) return act(builder, focus);
    path.shown(builder);
    if (focus) path.refocus(builder, focus);
  }

  // typed sends what is typed in a field, after a pause.
  function typed(builder, pause = PAUSE) {
    stop();
    const state = path.locked(builder) ? path.STATE.CHANGING : path.STATE.TYPED;
    Object.assign(builder, { state, failed: false, focus: undefined });
    path.tell(builder);
    timer = setTimeout(ask, pause, builder, true);
  }

  // text has the builder follow what is typed in the textarea.
  function text(builder) {
    stop();
    path.retyped(builder);
    timer = setTimeout(ask, PAUSE, builder, false);
  }

  Object.assign(path, { ask, act, view, typed, text, stop });
})();

// ---- before the form is sent
(function () {
  // settle gets every change into the textarea; false if that failed, was
  // refused, or the page was left: its builder takes no answer any more.
  async function settle(builder) {
    const page = window.pageSignal; // a swap puts another one there
    while (window.kontorPath.unsaved(builder)) {
      const taken = await window.kontorPath.ask(builder, true);
      if (taken === false || page?.aborted || !builder.root.isConnected) return false;
    }
    return !builder.refused;
  }

  Object.assign(window.kontorPath, { settle });
})();
