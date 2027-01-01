// What completes "$…" and "%…" in the line of text of the path builder
// (pathbuilder.js).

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
