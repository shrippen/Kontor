// Send the upload form with a bar that shows how much has gone (E-15).
// Without this script the browser sends the form by itself.
(function () {
  const form = document.querySelector("[data-upload]");
  if (!form) return;
  const box = form.querySelector(".progress");
  const bar = box.querySelector("i");
  const text = box.querySelector("[data-upload-text]");
  const button = form.querySelector("button");

  // A book goes to preview or auto only. The sentence about the chosen lane shows, the
  // others not. The browser keeps the lane, per kind, but not that Kontor stores by itself;
  // coming back to the page it may put one in without a change.
  const KEPT = { music: "kontor-upload-lane", book: "kontor-upload-lane-book" };
  const BOOK_LANES = ["preview", "auto"];
  const kind = form.querySelector("[data-upload-kind]");
  const lane = form.querySelector("[data-lane]");
  const book = () => Boolean(kind && kind.value);
  const kindKept = () => (book() ? KEPT.book : KEPT.music);
  function say() {
    for (const option of lane.options) option.hidden = option.disabled = book() && !BOOK_LANES.includes(option.value);
    if (lane.selectedOptions[0].disabled) lane.value = "preview";
    const chosen = (book() ? "book-" : "") + lane.value;
    for (const hint of form.querySelectorAll("[data-lane-hint]")) hint.hidden = hint.dataset.laneHint !== chosen;
  }
  function choose() {
    const kept = localStorage.getItem(kindKept());
    lane.value = [...lane.options].some((option) => option.value === kept) ? kept : "preview";
    say();
  }
  choose();
  if (kind) kind.addEventListener("change", choose);
  lane.addEventListener("change", () => {
    if (lane.value !== "auto") localStorage.setItem(kindKept(), lane.value);
    say();
  });
  window.addEventListener("pageshow", say, { signal: window.pageSignal });

  function stop(why) {
    text.textContent = why;
    bar.dataset.tier = "red";
    button.disabled = false;
  }

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const body = new FormData();
    let size = 0;
    for (const name of ["library", "lane", "name"]) {
      if (form.elements[name]) body.append(name, form.elements[name].value);
    }
    for (const input of form.querySelectorAll("input[type=file]")) {
      for (const file of input.files) {
        body.append("file", file, file.webkitRelativePath || file.name);
        size += file.size;
      }
    }

    box.hidden = false;
    if (size > Number(form.dataset.limit)) return stop(form.dataset.big);
    button.disabled = true;
    delete bar.dataset.tier;
    const send = new XMLHttpRequest();
    send.upload.onprogress = (e) => {
      const p = Math.floor(e.loaded * 100 / e.total);
      bar.style.setProperty("--p", p + "%");
      text.textContent = p < 100 ? p + " %" : form.dataset.landing;
    };
    send.onload = () => (send.status === 200 ? location.assign(send.responseURL) : stop(form.dataset.lost));
    send.onerror = () => stop(form.dataset.lost);
    send.open("POST", form.action);
    send.send(body);
  });
})();
