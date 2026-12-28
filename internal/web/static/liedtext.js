// The editor of lyrics: "set time" puts where the track is heard before the
// line of the cursor and goes to the next. What is not saved is kept in the tab
// and comes back with the page, until the file is another one.
(function () {
  const form = document.querySelector("[data-draft]");
  if (!form) return;
  const text = form.querySelector("textarea[name=text]");
  const tools = form.querySelector("[data-stamping]");
  const draft = drafting(form, text);
  if (tools) stamping(tools, text, draft);
})();

// drafting keeps what is not saved in the tab and brings it back. A draft of an
// earlier version of the file waits until the owner takes or drops it.
function drafting(form, text) {
  const note = form.querySelector("[data-restored]");
  const key = "kontor-lyrics:" + form.dataset.draft;
  const given = text.value;
  const stale = form.querySelector("[data-stale]");
  let held = false; // a draft of an earlier file awaits a decision

  const keep = () => {
    if (held) return;
    // A preview shows what is not saved yet, though the field is unchanged.
    if (text.value === given && !form.hasAttribute("data-unsaved")) return sessionStorage.removeItem(key);
    sessionStorage.setItem(key, JSON.stringify({ stamp: form.dataset.stamp, text: text.value }));
  };

  // hold has nothing written over the draft until it is taken or dropped.
  const hold = (on) => {
    held = text.readOnly = on;
    stale.hidden = !on;
    for (const b of form.querySelectorAll("[data-settime], button:not([type=button])")) b.disabled = on;
  };

  // After a preview the text of the server counts: it has the times shifted,
  // maybe back to what the file has. But only over the draft it was made of, not
  // over what was written since.
  const kept = JSON.parse(sessionStorage.getItem(key) ?? "null");
  if (!kept || kept.text === given || (kept.id && kept.id === form.dataset.sent)) keep();
  else if (kept.stamp !== form.dataset.stamp) hold(true);
  else {
    text.value = kept.text;
    note.hidden = false;
  }

  form.querySelector("[data-discard]").addEventListener("click", () => {
    text.value = given;
    note.hidden = true;
    keep();
    text.focus(); // the button is gone
  });
  form.querySelector("[data-take]").addEventListener("click", () => {
    hold(false);
    text.value = kept.text;
    keep();
    text.focus();
  });
  form.querySelector("[data-drop]").addEventListener("click", () => {
    hold(false);
    sessionStorage.removeItem(key);
    text.focus();
  });
  text.addEventListener("input", keep);
  // The draft gets a name as it is sent, which the preview returns. Sent twice it
  // keeps it; what is written later has none (keep).
  form.addEventListener("submit", () => {
    const draft = JSON.parse(sessionStorage.getItem(key) ?? "null");
    if (!draft) return;
    draft.id ??= `${Date.now()}-${Math.random()}`;
    form.elements.entwurf.value = draft.id;
    sessionStorage.setItem(key, JSON.stringify(draft));
  });
  // Back from the preview, the browser may show the page as it was left.
  addEventListener("pageshow", (event) => { if (event.persisted) location.reload(); }, { signal: window.pageSignal });

  return { keep, held: () => held };
}

// stamping has "set time" put where the track is heard before the line of the
// cursor.
function stamping(tools, text, draft) {
  const TIMES = /^(\s*\[\d+:\d{2}(?:[.:]\d+)?\])+\s*/;
  const ONE_TIME = /\[\d+:\d{2}(?:[.:]\d+)?\]/g;
  tools.hidden = false;
  const hint = tools.querySelector("[data-hint]");
  const usual = hint.textContent;

  const clock = (s) => {
    const hundredths = Math.round(s * 100);
    const pad = (n) => String(n).padStart(2, "0");
    return `${pad(Math.floor(hundredths / 6000))}:${pad(Math.floor(hundredths / 100) % 60)}.${pad(hundredths % 100)}`;
  };

  // seconds of a time as written, "[01:02.50]" or "[01:02:50]".
  const seconds = (time) => {
    const [minutes, rest] = time.slice(1, -1).split(/:(.*)/);
    return 60 * Number(minutes) + Number(rest.replace(":", "."));
  };

  // stamped is the line with the time heard before it. Of several times only the
  // nearest changes: the others are other places of the same words.
  const stamped = (old, heard) => {
    const times = old.match(TIMES)?.[0].match(ONE_TIME) ?? [];
    if (times.length < 2) return `[${clock(heard)}]${old.replace(TIMES, "")}`;
    const far = (time) => Math.abs(seconds(time) - heard);
    const nearest = times.reduce((best, time) => (far(time) < far(best) ? time : best));
    return old.replace(nearest, `[${clock(heard)}]`);
  };

  function set() {
    const heard = window.kontorHeard?.();
    const same = heard && new URL(heard.src, location.href).href === new URL(tools.dataset.stamping, location.href).href;
    hint.textContent = same ? usual : hint.dataset.first;
    if (!same || draft.held()) return;

    const value = text.value;
    // At 0, lastIndexOf would look at the first letter, and skip an empty line.
    const start = text.selectionStart && value.lastIndexOf("\n", text.selectionStart - 1) + 1;
    const end = value.indexOf("\n", start);
    const old = value.slice(start, end < 0 ? value.length : end);
    const line = stamped(old, heard.at);
    text.setRangeText(line, start, start + old.length);
    const next = Math.min(start + line.length + 1, text.value.length);
    text.setSelectionRange(next, next);
    text.focus();
    draft.keep();
  }

  tools.querySelector("[data-settime]").addEventListener("click", set);
  text.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey)) return;
    event.preventDefault();
    set();
  });
}
