// The builder of the path rules (templates/pathbuilder.html). The script holds
// the rules, changes them and sends them with the section as text; the server
// puts the language of the paths together and answers with the markup. The
// textarea of the section always holds the result, which the form sends.
//
//	click, typing ─► rules ─► POST bausteine ─► textarea, rules, markup
//	textarea typed ─► POST without rules ──────┘
//
// The page names blocks and rules by their place, so the rules in hand, the
// controls shown and the textarea have to agree. One thing at a time sees to
// that:
//
//	shown ─ typing in a field ──────► dirty ─► answer, in the background ─► shown
//	  └──── any other change, or the text ─► locked ─► answer ─────────────► shown
//	                                            └─ none ─► "once more", or the text
//
// Typing changes one value and no place, so it may go on meanwhile. Locked, the
// builder takes nothing. While a change is not in the textarea, nobody can
// write there and the page is not swapped (data-unsaved, kontorLive.dirty).
//
// window.kontorPath holds the parts; "builder" is the state of the page shown:
// root, source (the textarea), words, rules (null: to be read), open and
// adding ("rule-line-block" and "rule-line" shown), asText (rules), locked,
// dirty (a change is not in the textarea), failed (no answer came), refused (the
// server could not make the change), behind (not every control shows what was
// typed), focus (for "once more") and holding (the form).

// ---- the rules: what controls change in them
(function () {
  const NEW_TEXT = " - ";

  // where is the rule, line, block and condition an element belongs to.
  function where(el) {
    const number = (selector, name) => {
      const found = el.closest(selector);
      return found ? Number(found.dataset[name]) : null;
    };
    return { r: number("[data-rule]", "rule"), n: number("[data-line]", "line"), b: number("[data-block]", "block"), c: number("[data-cond]", "cond") };
  }

  function newBlock(what) {
    const [kind, field] = what.split(":");
    if (kind === "field") return { kind, field };
    if (kind === "text") return { kind, text: NEW_TEXT };
    return { kind, args: [] };
  }

  function asExpression(what) {
    const block = newBlock(what);
    if (block.kind === "field") return "$" + block.field;
    return block.kind === "text" ? block.text : "%aunique{}";
  }

  function setArg(block, i, value) {
    const args = (block.args ??= []);
    while (args.length <= i) args.push("");
    args[i] = value;
  }

  // typed is what a field says that the rules took from it. defaultValue stays
  // as the server sent it: kontorLive.dirty tells by it what was typed.
  const typed = new WeakMap();
  const taken = (el) => typed.get(el) ?? el.defaultValue;

  // undivided takes "/" out of a field: it divides folders, so no name has it.
  function undivided(el) {
    const at = el.selectionStart - el.value.slice(0, el.selectionStart).split("/").length + 1;
    if (!el.value.includes("/")) return;
    el.value = el.value.replaceAll("/", "");
    el.setSelectionRange(at, at);
  }

  // change takes a control of the builder into the rules; false if it has
  // none there.
  function change(builder, el) {
    const { r, n, b, c } = where(el);
    const rule = builder.rules[r];
    if (["text", "before", "after", "raw"].includes(el.dataset.set) || el.dataset.arg !== undefined) undivided(el);
    if (el.matches("[data-typed]")) {
      typed.set(el, el.value);
      builder.behind = true;
    }
    if (el.matches("[data-path]")) {
      rule.path = el.value;
      delete rule.levels;
      return true;
    }
    if (el.dataset.cond !== undefined) {
      rule.when[c][el.dataset.set] = el.value;
      return true;
    }
    const block = rule.levels?.[n]?.[b];
    if (!block) return false;
    if (el.dataset.arg !== undefined) {
      setArg(block, Number(el.dataset.arg), el.value);
      return true;
    }
    if (!el.dataset.set) return false;
    block[el.dataset.set] = el.type === "checkbox" ? (el.checked ? el.value : "") : el.value;
    if (block.case === "left" && !block.count) block.count = "1";
    return true;
  }

  window.kontorPath = { where, newBlock, asExpression, change, taken };
})();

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
  function why({ root, dirty }, error) {
    if (error === window.kontorLive.SIGNED_OUT) return root.dataset.out;
    return dirty ? root.dataset.lost : root.dataset.away;
  }

  // lost says that no answer came, and offers to ask once more.
  function lost(builder, error) {
    const { root } = builder;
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
  // tell shows the state to the page around and to the reader.
  function tell(builder) {
    const { root, source, locked, dirty, failed } = builder;
    root.toggleAttribute("data-unsaved", dirty);
    root.toggleAttribute("data-locked", locked);
    if (locked && !failed) root.setAttribute("aria-busy", "true");
    else root.removeAttribute("aria-busy");
    // Without an answer the text is the way left.
    source.readOnly = dirty && !failed;
  }

  // retyped has the text count: a change still waiting is given up.
  function retyped(builder) {
    Object.assign(builder, { rules: null, open: "", adding: "", locked: true, dirty: false, focus: undefined });
    tell(builder);
  }

  // The keys that act on a control: characters, Enter, arrows, erasing, Escape.
  const ACTING = /^(.|Enter|Arrow[A-Za-z]+|Delete|Backspace|Escape)$/;

  // guard swallows what would act on the locked builder. Tab, F5 and shortcuts
  // stay the browser's; what they paste is refused as "beforeinput".
  function guard(builder, event) {
    if (!builder.locked || event.target.closest("[data-again]")) return;
    const shortcut = event.ctrlKey || event.metaKey || event.altKey;
    if (event.type === "keydown" && (shortcut || !ACTING.test(event.key))) return;
    event.preventDefault();
    event.stopImmediatePropagation();
  }

  Object.assign(window.kontorPath, { tell, retyped, guard });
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
    const whole = builder.locked || reply.refused;
    builder.locked = builder.dirty = false;
    builder.focus = undefined; // done: "once more" after a later change stays put
    path.tell(builder);
    if (!live || whole) focus = path.replaced(builder, block, reply.place, focus);
    path.take(builder, reply, live && !whole, focus);
    if (reply.counting) timer = setTimeout(ask, RECOUNT_MS, builder, true);
    return true;
  }

  // act sends a change that is more than typing.
  function act(builder, focus) {
    Object.assign(builder, { locked: true, dirty: builder.rules !== null, focus });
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
    builder.dirty = true;
    builder.failed = false;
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
    while (builder.dirty) {
      const taken = await window.kontorPath.ask(builder, true);
      if (taken === false || page?.aborted || !builder.root.isConnected) return false;
    }
    return !builder.refused;
  }

  Object.assign(window.kontorPath, { settle });
})();

// ---- the suggestions in the line of text
(function () {
  const NAME_CHAR = /^[A-Za-z0-9_]/;
  const TOKEN = /(\$\{?|%)([A-Za-z_]*)$/; // what the suggestions complete
  const path = window.kontorPath;

  const listOf = (input) => input.parentElement.querySelector('[role="listbox"]');
  const choices = (input) => [...listOf(input).querySelectorAll('[role="option"]:not([hidden])')];
  const nameOf = (option) => option.dataset.insert.slice(1).replace("{", "");
  const token = (input) => input.value.slice(0, input.selectionStart).match(TOKEN);

  function close(input) {
    listOf(input).hidden = true;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
  }

  function mark(input, chosen) {
    for (const option of choices(input)) option.setAttribute("aria-selected", String(option === chosen));
    input.setAttribute("aria-activedescendant", chosen.id);
    chosen.scrollIntoView({ block: "nearest" });
  }

  // suggest lists what completes the "$…" or "%…" before the cursor.
  function suggest(input) {
    const found = token(input);
    if (!found) return close(input);
    const [, sign, typed] = found;
    const options = [...listOf(input).querySelectorAll('[role="option"]')];
    const exact = (option) => Number(nameOf(option) !== typed.toLowerCase());
    options.forEach((option, i) => {
      option.dataset.at ??= i;
      option.id ||= `${listOf(input).id}-${i}`;
      option.setAttribute("aria-selected", "false");
      option.hidden = option.dataset.insert[0] !== sign[0] || !nameOf(option).startsWith(typed.toLowerCase());
    });
    listOf(input).append(...options.sort((a, b) => exact(a) - exact(b) || a.dataset.at - b.dataset.at));
    if (!choices(input).length) return close(input);
    listOf(input).hidden = false;
    input.setAttribute("aria-expanded", "true");
    input.removeAttribute("aria-activedescendant");
  }

  // insert puts text at the cursor of the line, in place of what began it.
  function insert(builder, input, text, replaced = 0) {
    const from = input.selectionStart - replaced;
    const after = input.value.slice(input.selectionEnd);
    if (text.startsWith("$") && NAME_CHAR.test(after)) text = "${" + text.slice(1) + "}";
    input.value = input.value.slice(0, from) + text + after;
    input.focus();
    input.setSelectionRange(from + text.length, from + text.length);
    close(input);
    path.change(builder, input);
    path.typed(builder, 0);
  }

  function pick(builder, input, option) {
    insert(builder, input, option.dataset.insert, token(input)?.[0].length ?? 0);
  }

  Object.assign(path, { close, suggest, insert, pick, mark, listOf, choices });
})();

// ---- the keys of the suggestions
(function () {
  const path = window.kontorPath;
  const { close, pick, mark, listOf, choices } = path;

  // take picks the chosen suggestion; without a choice the list closes and the
  // key stays the line's.
  function take(builder, input, chosen) {
    if (!chosen) {
      close(input);
      return false;
    }
    pick(builder, input, chosen);
    return true;
  }

  // listKey moves in the open suggestions; false for a key that is not theirs.
  // Enter and Tab take only what the arrows chose.
  function listKey(builder, event, input) {
    if (listOf(input).hidden) return false;
    const all = choices(input);
    const at = all.findIndex((option) => option.getAttribute("aria-selected") === "true");
    if (event.key === "Enter" || event.key === "Tab") return take(builder, input, all[at]);
    if (event.key === "ArrowDown") mark(input, all[(at + 1) % all.length]);
    else if (event.key === "ArrowUp") mark(input, all[(Math.max(at, 0) - 1 + all.length) % all.length]);
    else if (event.key === "Escape") close(input);
    else return false;
    return true;
  }

  path.listKey = listKey;
})();

// ---- lists of blocks and rules
(function () {
  // move swaps the entry i of list with its neighbour.
  function move(list, i, by) {
    [list[i], list[i + by]] = [list[i + by], list[i]];
  }

  Object.assign(window.kontorPath, { move });
})();

// ---- what the buttons do with blocks and lines
(function () {
  const path = window.kontorPath;
  const { move } = path;

  function shift(builder, { r, n, b }, by) {
    const line = builder.rules[r].levels[n];
    move(line, b, by);
    builder.open = `${r}-${n}-${b + by}`;
    path.act(builder, `a-${builder.open}-${by < 0 ? "left" : "right"}`);
  }

  // carry takes a block into the line above or below.
  function carry(builder, { r, n, b }, by) {
    const lines = builder.rules[r].levels;
    const [block] = lines[n].splice(b, 1);
    const to = lines[n + by];
    const at = by < 0 ? to.length : 0;
    to.splice(at, 0, block);
    builder.open = `${r}-${n + by}-${at}`;
    path.act(builder, "b-" + builder.open);
  }

  // add puts a block at the end of a line, or into the one line of text.
  function add(builder, el, what) {
    const { r, n } = path.where(el);
    if (n === null) return path.insert(builder, builder.root.querySelector(`[data-key="path-${r}"]`), path.asExpression(what));
    const line = builder.rules[r].levels[n];
    line.push(path.newBlock(what));
    builder.adding = "";
    builder.open = `${r}-${n}-${line.length - 1}`;
    path.act(builder, "b-" + builder.open);
  }

  const blocks = {
    open(builder, { r, n, b }) {
      const key = `${r}-${n}-${b}`;
      builder.open = builder.open === key ? "" : key;
      builder.adding = "";
      path.view(builder, "b-" + key);
    },
    plus(builder, { r, n }) {
      const key = `${r}-${n}`;
      builder.adding = builder.adding === key ? "" : key;
      builder.open = "";
      path.view(builder, "plus-" + key);
    },
    left: (builder, at) => shift(builder, at, -1),
    right: (builder, at) => shift(builder, at, 1),
    up: (builder, at) => carry(builder, at, -1),
    down: (builder, at) => carry(builder, at, 1),
    remove(builder, { r, n, b }) {
      builder.rules[r].levels[n].splice(b, 1);
      builder.open = "";
      path.act(builder, `plus-${r}-${n}`);
    },
    "line-add"(builder, { r }) {
      const lines = builder.rules[r].levels;
      const n = lines.length - 1;
      lines.splice(n, 0, []);
      builder.adding = `${r}-${n}`;
      builder.open = "";
      path.act(builder, `add-${r}-${n}-text`);
    },
    "line-remove"(builder, { r, n }) {
      builder.rules[r].levels.splice(n, 1);
      builder.open = builder.adding = "";
      path.act(builder, `ladd-${r}`);
    },
  };

  Object.assign(path, { add, actions: blocks });
})();

// ---- what the buttons do with rules and conditions
(function () {
  const DEFAULT_COND = { music: "albumtypes", books: "inseries" };
  const FRESH = [[{ kind: "field", field: "album" }], [{ kind: "field", field: "title" }]];
  const path = window.kontorPath;

  // The rules marked "as text" follow their rule.
  function moveRule(builder, r, by) {
    const { rules, asText } = builder;
    path.move(rules, r, by);
    const here = asText.delete(r), there = asText.delete(r + by);
    if (here) asText.add(r + by);
    if (there) asText.add(r);
    builder.open = builder.adding = "";
  }

  Object.assign(path.actions, {
    mode(builder, { r }) {
      if (!builder.asText.delete(r)) builder.asText.add(r);
      builder.open = builder.adding = "";
      path.view(builder, builder.asText.has(r) ? `path-${r}` : `mode-${r}`);
    },
    "rule-up"(builder, { r }) { moveRule(builder, r, -1); path.act(builder, `up-${r - 1}`); },
    "rule-down"(builder, { r }) { moveRule(builder, r, 1); path.act(builder, `down-${r + 1}`); },
    "rule-remove"(builder, { r }) {
      builder.rules.splice(r, 1);
      builder.asText.clear();
      builder.open = builder.adding = "";
      path.act(builder, "rule-add");
    },
    // A new rule starts as a copy of the last, before it.
    "rule-add"(builder) {
      const { rules, words } = builder;
      const last = rules.at(-1);
      // A last line changed as text has no blocks yet.
      const copy = last ? { path: last.path, levels: structuredClone(last.levels) } : { path: "", levels: FRESH };
      const at = Math.max(0, rules.length - 1);
      const field = DEFAULT_COND[words];
      // The only rule is the last one: it takes all that is left.
      const when = rules.length ? [{ field, has: "" }] : [];
      builder.asText.delete(at);
      rules.splice(at, 0, { from: -1, when, ...copy });
      builder.open = builder.adding = "";
      path.act(builder, when.length ? `ch-${at}-${field}` : "plus-0-0");
    },
    "cond-add"(builder, { r }, { dataset: { field } }) {
      (builder.rules[r].when ??= []).push({ field, has: "" });
      path.act(builder, `ch-${r}-${field}`);
    },
    "cond-remove"(builder, { r, c }) {
      builder.rules[r].when.splice(c, 1);
      path.act(builder, `cadd-${r}`);
    },
  });
})();

// ---- sending the form
(function () {
  const path = window.kontorPath;

  // hold keeps the form back until the textarea has the changes, then sends it
  // with the same button. Before swap.js, which leaves a prevented submit.
  async function hold(builder, event) {
    if (!builder.dirty) return;
    event.preventDefault();
    if (builder.holding) return;
    builder.holding = true;
    const { target: form, submitter } = event;
    const settled = await path.settle(builder);
    builder.holding = false;
    if (!form.isConnected) return;
    if (!settled) return builder.root.querySelector('[data-lost-said], [data-live="wrong"]')?.scrollIntoView({ block: "center" });
    form.requestSubmit(submitter);
  }

  path.hold = hold;
})();

// ---- a button pressed, a choice made
(function () {
  const path = window.kontorPath;

  function clicked(builder, event) {
    if (event.target.closest("[data-again]")) return path.ask(builder, false, builder.focus ?? (builder.open && "b-" + builder.open));
    const option = event.target.closest('[role="option"]');
    if (option) return path.pick(builder, option.closest(".combo-search").querySelector("input"), option);
    const button = event.target.closest("[data-act]");
    if (!button) return;
    if (button.dataset.act === "add") return path.add(builder, button, button.dataset.add);
    path.actions[button.dataset.act](builder, path.where(button), button);
  }

  // A typed field that is left sends at once what is not sent yet; the controls
  // stay, as one of them may be just pressed.
  function changed(builder, el) {
    if (builder.locked) return; // the answer brings the choice back
    if (el.matches("[data-add-more]")) return choose(builder, el);
    if (el.matches("[data-typed]")) return builder.dirty && path.typed(builder, 0);
    if (!path.change(builder, el)) return;
    // The conditions come back sorted: the field names its control.
    path.act(builder, el.dataset.set === "field" ? `cf-${path.where(el).r}-${el.value}` : el.dataset.key);
  }

  // choose adds what "more" names, and has it name nothing again.
  function choose(builder, el) {
    const what = el.value;
    el.value = "";
    if (what) path.add(builder, el, what);
  }

  Object.assign(path, { clicked, changed });
})();

// ---- the events of the page shown
(function () {
  const path = window.kontorPath;

  // escape closes what is open and gives the focus back.
  function escape(builder, el) {
    const { r, n, b } = path.where(el);
    if (b === null && !el.closest(".pb-adder")) return;
    builder.open = builder.adding = "";
    path.shown(builder);
    path.refocus(builder, b !== null ? `b-${r}-${n}-${b}` : `plus-${r}-${n}`);
  }

  function pressed(builder, event) {
    const el = event.target;
    if (el.matches("[data-path]") && path.listKey(builder, event, el)) return event.preventDefault();
    if (event.key === "Enter" && el.matches("input")) {
      event.preventDefault(); // the form is for trying the rules
      return path.typed(builder, 0);
    }
    if (event.key === "Escape") escape(builder, el);
  }

  function wire(builder) {
    const { root, source } = builder;
    source.form.addEventListener("submit", (event) => path.hold(builder, event), { signal: window.pageSignal });
    for (const type of ["click", "mousedown", "keydown", "beforeinput"]) {
      root.addEventListener(type, (event) => path.guard(builder, event), true);
    }
    root.addEventListener("click", (event) => path.clicked(builder, event));
    // A press on a suggestion leaves the focus in the line.
    root.addEventListener("mousedown", (event) => { if (event.target.closest('[role="option"]')) event.preventDefault(); });
    root.addEventListener("input", (event) => {
      const el = event.target;
      // A composed input cannot be refused before: it is taken back.
      if (!el.matches("[data-typed]")) return;
      if (builder.locked) {
        el.value = path.taken(el);
        return;
      }
      if (!path.change(builder, el)) return;
      if (el.matches("[data-path]")) path.suggest(el);
      path.typed(builder);
    });
    root.addEventListener("change", (event) => path.changed(builder, event.target));
    root.addEventListener("focusout", (event) => { if (event.target.matches("[data-path]")) path.close(event.target); });
    root.addEventListener("keydown", (event) => pressed(builder, event));
    source.addEventListener("input", () => path.text(builder));
  }

  const root = document.querySelector("[data-path-builder]");
  const source = root?.closest("form")?.elements[root.dataset.source];
  if (!source) return;
  const builder = { root, source, words: root.dataset.words, rules: null, open: "", adding: "", asText: new Set(), locked: true, dirty: false, failed: false, refused: false, behind: false, focus: undefined, holding: false };
  wire(builder);
  window.pageSignal?.addEventListener("abort", path.stop);
  path.ask(builder, false);
})();
