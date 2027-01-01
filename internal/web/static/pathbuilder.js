// The builder of the path rules (templates/pathbuilder.html). The script holds
// the rules, changes them and sends them with the section as text; the server
// puts the language of the paths together and answers with the markup. The
// textarea of the section always holds the result, which the form sends.
//
//	click, typing ─► rules ─► POST bausteine ─► textarea, rules, markup
//	textarea typed ─► POST without rules ──────┘
//
// Three scripts, loaded in this order; window.kontorPath holds their parts:
//
//	pathask.js      asking the server, and the lock meanwhile
//	pathsuggest.js  what completes the line of text
//	pathbuilder.js  the rules, the buttons and the events; starts the builder
//
// "builder" is the state of the page shown: root, source (the textarea), words,
// rules (null: to be read), open and adding ("rule-line-block" and "rule-line"
// shown), asText (rules), state (of the lock, pathask.js), failed (no answer
// came), refused (the server could not make the change), behind (not every
// control shows what was typed), focus (for "once more") and holding (the
// form).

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

  Object.assign(window.kontorPath, { where, newBlock, asExpression, change, taken });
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
    if (!path.unsaved(builder)) return;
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
    if (path.locked(builder)) return; // the answer brings the choice back
    if (el.matches("[data-add-more]")) return choose(builder, el);
    if (el.matches("[data-typed]")) return path.unsaved(builder) && path.typed(builder, 0);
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
      if (path.locked(builder)) {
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
  const builder = { root, source, words: root.dataset.words, rules: null, open: "", adding: "", asText: new Set(), state: path.STATE.READING, failed: false, refused: false, behind: false, focus: undefined, holding: false };
  wire(builder);
  window.pageSignal?.addEventListener("abort", path.stop);
  path.ask(builder, false);
})();
