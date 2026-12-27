// The editor of lyrics: "set time" puts where the track is heard before the
// line of the cursor and goes to the next. What is not saved is kept in the tab
// and comes back with the page, until the file is another one.
(function () {
  const form = document.querySelector("[data-draft]");
  if (!form) return;
  const text = form.querySelector("textarea[name=text]");
  const note = form.querySelector("[data-restored]");
  const tools = form.querySelector("[data-stamping]");
  const key = "kontor-lyrics:" + form.dataset.draft;
  const given = text.value;
  const TIMES = /^(\[\d+:\d{2}(?:[.:]\d+)?\])+\s*/;

  const keep = () => {
    // A preview shows what is not saved yet, though the field is unchanged.
    if (text.value === given && !form.hasAttribute("data-unsaved")) return sessionStorage.removeItem(key);
    sessionStorage.setItem(key, JSON.stringify({ stamp: form.dataset.stamp, text: text.value }));
  };

  const kept = JSON.parse(sessionStorage.getItem(key) ?? "null");
  if (kept?.stamp === form.dataset.stamp && kept.text !== given) {
    text.value = kept.text;
    note.hidden = false;
  } else keep();

  form.querySelector("[data-discard]").addEventListener("click", () => {
    text.value = given;
    note.hidden = true;
    sessionStorage.removeItem(key);
  });
  text.addEventListener("input", keep);

  if (!tools) return;
  tools.hidden = false;
  const hint = tools.querySelector("[data-hint]");
  const usual = hint.textContent;

  const clock = (s) => {
    const hundredths = Math.round(s * 100);
    const pad = (n) => String(n).padStart(2, "0");
    return `${pad(Math.floor(hundredths / 6000))}:${pad(Math.floor(hundredths / 100) % 60)}.${pad(hundredths % 100)}`;
  };

  function set() {
    const heard = window.kontorHeard?.();
    const same = heard && new URL(heard.src, location.href).href === new URL(tools.dataset.stamping, location.href).href;
    hint.textContent = same ? usual : hint.dataset.first;
    if (!same) return;

    const value = text.value;
    const start = value.lastIndexOf("\n", text.selectionStart - 1) + 1;
    const end = value.indexOf("\n", start);
    const old = value.slice(start, end < 0 ? value.length : end);
    const line = `[${clock(heard.at)}]${old.replace(TIMES, "")}`;
    text.setRangeText(line, start, start + old.length);
    const next = Math.min(start + line.length + 1, text.value.length);
    text.setSelectionRange(next, next);
    text.focus();
    keep();
  }

  tools.querySelector("[data-settime]").addEventListener("click", set);
  text.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey)) return;
    event.preventDefault();
    set();
  });
})();
