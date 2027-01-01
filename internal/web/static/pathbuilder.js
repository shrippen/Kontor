// The builder of the path rules (templates/pathbuilder.html). The script holds
// the rules, changes them and sends them with the section as text; the server
// puts the language of the paths together and answers with the markup. The
// textarea of the section always holds the result, which the form sends.
//
//	click, typing ─► rules ─► POST bausteine ─► textarea, rules, markup
//	textarea typed ─► POST without rules ──────┘
//
// window.kontorPath holds the parts; "builder" is the state of the page shown:
// root, source (the textarea), words, rules (null: to be read), open and
// adding ("rule-line-block" and "rule-line" shown), asText (rules).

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

  // change takes a control of the builder into the rules; false if it has
  // none there.
  function change(builder, el) {
    const { r, n, b, c } = where(el);
    const rule = builder.rules[r];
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
    block[el.dataset.set] = el.type === "checkbox" ? (el.checked ? "$" : "") : el.value;
    if (block.case === "left" && !block.count) block.count = "1";
    return true;
  }

  window.kontorPath = { where, newBlock, asExpression, change };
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
        for (const chip of line.querySelectorAll(".pb-chip")) chip.setAttribute("aria-expanded", String(open === at + "-" + chip.dataset.block));
        line.querySelector(".pb-adder").hidden = adding !== at;
        line.querySelector(".pb-plus").setAttribute("aria-expanded", String(adding === at));
      }
    }
  }

  // refocus gives the focus to the control of key, or to the block it was of.
  function refocus({ root, open, adding }, key) {
    const find = (k) => root.querySelector(`[data-key="${k}"]:not(:disabled)`);
    (find(key) ?? find("b-" + open) ?? find("plus-" + adding))?.focus();
  }

  function lost({ root }) {
    root.hidden = false;
    if (root.querySelector("[data-lost-said]")) return;
    const said = document.createElement("p");
    said.className = "callout callout-warn";
    said.setAttribute("role", "alert");
    said.dataset.lostSaid = "";
    said.textContent = root.dataset.lost;
    root.prepend(said);
  }

  // swapLive replaces what is marked data-live, leaving what is typed in; false
  // if the answer has other parts.
  function swapLive(root, next) {
    const parts = [...root.querySelectorAll("[data-live]")];
    const fresh = parts.map((part) => next.querySelector(`[data-live="${part.dataset.live}"]`));
    if (!parts.length || fresh.includes(null)) return false;
    parts.forEach((part, i) => part.replaceChildren(...fresh[i].childNodes));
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

    const key = focus ?? (root.contains(document.activeElement) ? document.activeElement.dataset.key : "");
    builder.rules = reply.rules;
    root.replaceChildren(...next.body.childNodes);
    shown(builder);
    if (key) refocus(builder, key);
  }

  Object.assign(window.kontorPath, { shown, refocus, lost, take });
})();

// ---- asking the server
(function () {
  const PAUSE = 300, RECOUNT_MS = 1000;
  let timer = 0, asking = null; // asking aborts the request under way

  function stop() {
    clearTimeout(timer);
    asking?.abort();
  }

  // send asks for what the rules, or else the text, give. live: a field of the
  // builder is typed in.
  async function send(builder, live, focus) {
    stop();
    asking = new AbortController();
    const { signal } = asking;
    const { root, source, words, rules } = builder;
    const body = new URLSearchParams({ modell: JSON.stringify({ words, section: source.value, rules }) });
    const limits = [signal, window.pageSignal, AbortSignal.timeout(window.kontorLive.ANSWER_MS)];

    let reply;
    try {
      const res = await fetch(root.dataset.url, { method: "POST", body, redirect: "manual", signal: AbortSignal.any(limits.filter(Boolean)) });
      if (!res.ok) throw new Error(res.status);
      reply = await res.json();
    } catch {
      if (!signal.aborted && !window.pageSignal?.aborted) window.kontorPath.lost(builder);
      return;
    }
    if (signal.aborted || !root.isConnected) return;
    window.kontorPath.take(builder, reply, live, focus);
    if (reply.counting) timer = setTimeout(send, RECOUNT_MS, builder, true);
  }

  function later(builder, live) {
    stop();
    timer = setTimeout(send, PAUSE, builder, live);
  }

  Object.assign(window.kontorPath, { send, later, stop });
})();

// ---- the suggestions in the line of text
(function () {
  const NAME_CHAR = /^[A-Za-z0-9_]/;
  const TOKEN = /(\$\{?|%)([A-Za-z_]*)$/; // what the suggestions complete
  const path = window.kontorPath;

  const listOf = (input) => input.parentElement.querySelector('[role="listbox"]');
  const choices = (input) => [...listOf(input).querySelectorAll('[role="option"]:not([hidden])')];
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
    let first = null;
    listOf(input).querySelectorAll('[role="option"]').forEach((option, i) => {
      option.id ||= `${listOf(input).id}-${i}`;
      const name = option.dataset.insert.slice(1).replace("{", "");
      option.hidden = option.dataset.insert[0] !== sign[0] || !name.startsWith(typed.toLowerCase());
      if (!option.hidden) first ??= option;
    });
    if (!first) return close(input);
    listOf(input).hidden = false;
    input.setAttribute("aria-expanded", "true");
    mark(input, first);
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
    path.send(builder, true);
  }

  function pick(builder, input, option) {
    insert(builder, input, option.dataset.insert, token(input)?.[0].length ?? 0);
  }

  // listKey moves in the open suggestions; false for a key that is not theirs.
  function listKey(builder, event, input) {
    if (listOf(input).hidden) return false;
    const all = choices(input);
    const at = all.findIndex((option) => option.getAttribute("aria-selected") === "true");
    if (event.key === "ArrowDown") mark(input, all[(at + 1) % all.length]);
    else if (event.key === "ArrowUp") mark(input, all[(at - 1 + all.length) % all.length]);
    else if (event.key === "Enter" || event.key === "Tab") pick(builder, input, all[at]);
    else if (event.key === "Escape") close(input);
    else return false;
    return true;
  }

  Object.assign(path, { close, suggest, insert, pick, listKey });
})();

// ---- what the buttons do with blocks and lines
(function () {
  const path = window.kontorPath;

  // move swaps the entry i of list with its neighbour.
  function move(list, i, by) {
    [list[i], list[i + by]] = [list[i + by], list[i]];
  }

  function shift(builder, { r, n, b }, by) {
    move(builder.rules[r].levels[n], b, by);
    builder.open = `${r}-${n}-${b + by}`;
    path.send(builder, false, `a-${builder.open}-${by < 0 ? "left" : "right"}`);
  }

  // carry takes a block into the line above or below.
  function carry(builder, { r, n, b }, by) {
    const lines = builder.rules[r].levels;
    const [block] = lines[n].splice(b, 1);
    const to = lines[n + by];
    const at = by < 0 ? to.length : 0;
    to.splice(at, 0, block);
    builder.open = `${r}-${n + by}-${at}`;
    path.send(builder, false, "b-" + builder.open);
  }

  // add puts a block at the end of a line, or into the one line of text.
  function add(builder, el, what) {
    const { r, n } = path.where(el);
    if (n === null) return path.insert(builder, builder.root.querySelector(`[data-key="path-${r}"]`), path.asExpression(what));
    const line = builder.rules[r].levels[n];
    line.push(path.newBlock(what));
    builder.adding = "";
    builder.open = `${r}-${n}-${line.length - 1}`;
    path.send(builder, false, "b-" + builder.open);
  }

  const blocks = {
    open(builder, { r, n, b }) {
      const key = `${r}-${n}-${b}`;
      builder.open = builder.open === key ? "" : key;
      builder.adding = "";
      path.shown(builder);
    },
    plus(builder, { r, n }) {
      const key = `${r}-${n}`;
      builder.adding = builder.adding === key ? "" : key;
      builder.open = "";
      path.shown(builder);
    },
    left: (builder, at) => shift(builder, at, -1),
    right: (builder, at) => shift(builder, at, 1),
    up: (builder, at) => carry(builder, at, -1),
    down: (builder, at) => carry(builder, at, 1),
    remove(builder, { r, n, b }) {
      builder.rules[r].levels[n].splice(b, 1);
      builder.open = "";
      path.send(builder, false, `plus-${r}-${n}`);
    },
    "line-add"(builder, { r }) {
      const lines = builder.rules[r].levels;
      const n = lines.length - 1;
      lines.splice(n, 0, []);
      builder.adding = `${r}-${n}`;
      builder.open = "";
      path.send(builder, false, `add-${r}-${n}-text`);
    },
    "line-remove"(builder, { r, n }) {
      builder.rules[r].levels.splice(n, 1);
      builder.open = builder.adding = "";
      path.send(builder, false, `ladd-${r}`);
    },
  };

  Object.assign(path, { add, actions: blocks, move });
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
      path.shown(builder);
      if (builder.asText.has(r)) builder.root.querySelector(`[data-key="path-${r}"]`)?.focus();
    },
    "rule-up"(builder, { r }) { moveRule(builder, r, -1); path.send(builder, false, `up-${r - 1}`); },
    "rule-down"(builder, { r }) { moveRule(builder, r, 1); path.send(builder, false, `down-${r + 1}`); },
    "rule-remove"(builder, { r }) {
      builder.rules.splice(r, 1);
      builder.asText.clear();
      builder.open = builder.adding = "";
      path.send(builder, false, "rule-add");
    },
    // A new rule starts as a copy of the last, before it.
    "rule-add"(builder) {
      const { rules, words } = builder;
      const levels = structuredClone(rules.at(-1)?.levels ?? FRESH);
      const at = Math.max(0, rules.length - 1);
      builder.asText.delete(at);
      rules.splice(at, 0, { from: -1, when: [{ field: DEFAULT_COND[words], has: "" }], path: "", levels });
      builder.open = builder.adding = "";
      path.send(builder, false, `ch-${at}-0`);
    },
    "cond-add"(builder, { r }) {
      const when = (builder.rules[r].when ??= []);
      when.push({ field: DEFAULT_COND[builder.words], has: "" });
      path.send(builder, false, `ch-${r}-${when.length - 1}`);
    },
    "cond-remove"(builder, { r, c }) {
      builder.rules[r].when.splice(c, 1);
      path.send(builder, false, `cadd-${r}`);
    },
  });
})();

// ---- the events of the page shown
(function () {
  const path = window.kontorPath;

  function clicked(builder, event) {
    const option = event.target.closest('[role="option"]');
    if (option) return path.pick(builder, option.closest(".combo-search").querySelector("input"), option);
    const button = event.target.closest("[data-act]");
    if (!button || !builder.rules) return;
    if (button.dataset.act === "add") return path.add(builder, button, button.dataset.add);
    path.actions[button.dataset.act](builder, path.where(button));
  }

  // "change" of a typed field: it is left, so the whole builder may be new.
  function changed(builder, el) {
    if (!builder.rules) return;
    if (el.matches("[data-add-more]")) return el.value && path.add(builder, el, el.value);
    if (el.matches("[data-typed]") || path.change(builder, el)) path.send(builder, false);
  }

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
      return path.send(builder, false);
    }
    if (event.key === "Escape") escape(builder, el);
  }

  function wire(builder) {
    const { root, source } = builder;
    root.addEventListener("click", (event) => clicked(builder, event));
    // A press on a suggestion leaves the focus in the line.
    root.addEventListener("mousedown", (event) => { if (event.target.closest('[role="option"]')) event.preventDefault(); });
    root.addEventListener("input", (event) => {
      const el = event.target;
      if (!el.matches("[data-typed]") || !builder.rules || !path.change(builder, el)) return;
      if (el.matches("[data-path]")) path.suggest(el);
      path.later(builder, true);
    });
    root.addEventListener("change", (event) => changed(builder, event.target));
    root.addEventListener("focusout", (event) => { if (event.target.matches("[data-path]")) path.close(event.target); });
    root.addEventListener("keydown", (event) => pressed(builder, event));
    source.addEventListener("input", () => {
      builder.rules = null;
      builder.open = builder.adding = "";
      path.later(builder, false);
    });
  }

  const root = document.querySelector("[data-path-builder]");
  const source = root?.closest("form")?.elements[root.dataset.source];
  if (!source) return;
  const builder = { root, source, words: root.dataset.words, rules: null, open: "", adding: "", asText: new Set() };
  wire(builder);
  window.pageSignal?.addEventListener("abort", path.stop);
  path.send(builder, false);
})();
