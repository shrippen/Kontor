// The bar for many folders sticks to the lower edge, and what the keyboard
// focuses is scrolled above it, or above the menu of a phone. Without
// JavaScript the bar stays below the lists and covers nothing.
(function () {
  const bar = document.querySelector(".inbox-many");
  bar.classList.add("is-sticky");

  // low is how much of the window's lower edge is covered.
  function low() {
    if (bar.offsetHeight) return bar.offsetHeight + parseFloat(getComputedStyle(bar).bottom);
    return document.querySelector(".bottom-nav")?.offsetHeight ?? 0; // 0 where the menu is hidden
  }

  document.addEventListener("focusin", (event) => {
    if (bar.contains(event.target) || !event.target.matches(":focus-visible")) return;
    const focused = event.target;
    // After the browser has scrolled by itself.
    requestAnimationFrame(() => {
      document.documentElement.style.scrollPaddingBottom = low() + "px";
      focused.scrollIntoView({ block: "nearest", behavior: "instant" });
    });
  });
})();
