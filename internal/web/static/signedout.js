// After a sign-out "back" would show the last page to whoever comes next, as the
// browser kept it. Pages stay kept all the same, else "back" loses what was typed;
// so a page that comes back looks for the mark the sign-out left (signin.go).
//
//   sign out ─► cookie kontor_out ─► "back" ─► mark there? ─► sign-in page
(() => {
  const mark = `${document.currentScript.dataset.mark}=`; // as the server names it
  const signedOut = () => document.cookie.split("; ").some((one) => one.startsWith(mark));

  const leave = () => {
    document.documentElement.style.display = "none";
    location.replace("/anmelden");
  };

  // Loaded again from what the browser kept of the answer.
  if (performance.getEntriesByType("navigation")[0]?.type === "back_forward" && signedOut()) {
    leave();
  }

  // Shown again as it was left. The event of a swap is not "persisted".
  addEventListener("pageshow", (event) => {
    if (event.persisted && signedOut()) {
      leave();
    }
  });
})();
