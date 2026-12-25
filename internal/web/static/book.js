// A wrong field in a closed fold opens it, so that the browser can point to
// it. The form asks for this check only with JavaScript: without, the server
// says what is wrong.
(function () {
  const form = document.getElementById("buch");
  form.noValidate = false;
  form.addEventListener("invalid", (event) => {
    const fold = event.target.closest("details");
    if (!fold || fold.open) return;
    fold.open = true;
    // The first wrong field is asked again once it shows: focus and bubble
    // go to it. A field further up has them already.
    if (event.target !== form.querySelector("input:invalid, textarea:invalid")) return;
    // Two frames: in the first the field does not show yet.
    requestAnimationFrame(() => requestAnimationFrame(() => event.target.reportValidity()));
  }, true);
})();
