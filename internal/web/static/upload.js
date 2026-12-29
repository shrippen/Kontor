// Send the upload form with a bar that shows how much has gone (E-15).
// Without this script the browser sends the form by itself.
(function () {
  const form = document.querySelector("[data-upload]");
  if (!form) return;
  const box = form.querySelector(".progress");
  const bar = box.querySelector("i");
  const text = box.querySelector("[data-upload-text]");
  const button = form.querySelector("button");

  // The sentence about the chosen lane shows, the others not. The browser keeps
  // the choice, but not that Kontor stores by itself; coming back to the page it may put one in without a change.
  const KEPT = "kontor-upload-lane";
  const lane = form.querySelector("[data-lane]");
  const kept = localStorage.getItem(KEPT);
  if ([...lane.options].some((option) => option.value === kept)) lane.value = kept;
  function say() {
    for (const hint of form.querySelectorAll("[data-lane-hint]")) hint.hidden = hint.dataset.laneHint !== lane.value;
  }
  say();
  lane.addEventListener("change", () => {
    if (lane.value !== "auto") localStorage.setItem(KEPT, lane.value);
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
    for (const name of ["lane", "name"]) body.append(name, form.elements[name].value);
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
