// The bar for many folders says how many are ticked and sticks to the lower
// edge; what the keyboard focuses is scrolled above it, or above the menu of a
// phone. Without JavaScript the bar stays below the lists and covers nothing.
(function () {
  const bar = document.querySelector(".inbox-many");
  const count = bar.querySelector("[data-of]");
  const ticked = () => [...document.querySelectorAll("input[name=pick]:checked")];
  bar.classList.add("is-sticky");

  function say() {
    count.textContent = count.dataset.of.replace("%s", ticked().length);
  }

  // A browser brings ticks back after "back", but not the fold they are in.
  window.addEventListener("pageshow", () => {
    for (const box of ticked()) {
      const fold = box.closest("details");
      if (fold) fold.open = true;
    }
    say();
  }, { signal: window.pageSignal });
  document.addEventListener("change", say, { signal: window.pageSignal });

  // The notes of the page lie above the bar, wherever on the page it stands:
  // how far up that is, is told to kontor.css.
  const sizes = new ResizeObserver(lift);
  function lift() {
    const root = document.documentElement;
    const box = bar.getBoundingClientRect();
    const shown = box.height > 0 && box.top < innerHeight && box.bottom > 0;
    root.toggleAttribute("data-many", shown);
    if (shown) root.style.setProperty("--many-lift", `${Math.ceil(innerHeight - box.top)}px`);
    if (!bar.isConnected) sizes.disconnect();
  }
  sizes.observe(bar);
  sizes.observe(document.body);
  window.addEventListener("scroll", lift, { passive: true, signal: window.pageSignal });
  window.addEventListener("resize", lift, { signal: window.pageSignal });

  // low is how much of the window's lower edge is covered.
  function low() {
    if (bar.offsetHeight) return Math.ceil(bar.getBoundingClientRect().height + parseFloat(getComputedStyle(bar).bottom)) + 1;
    // The menu and what plays; 0 where the menu is hidden.
    return (document.querySelector(".bottom-nav")?.offsetHeight ?? 0) + (document.getElementById("player")?.offsetHeight ?? 0);
  }

  document.addEventListener("focusin", (event) => {
    if (bar.contains(event.target) || event.target.closest("[data-restoring]") || !event.target.matches(":focus-visible")) return;
    // A check box is a dot under its label: that is what has to be seen.
    const focused = event.target.closest("label.check") ?? event.target;
    // After the browser has scrolled by itself.
    requestAnimationFrame(() => {
      document.documentElement.style.scrollPaddingBottom = low() + "px";
      focused.scrollIntoView({ block: "nearest", behavior: "instant" });
    });
  }, { signal: window.pageSignal });
})();
