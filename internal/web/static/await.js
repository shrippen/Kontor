// A page that waits for a search (data-await) is shown anew once the wait is
// gone from it, by its own link, which stays for who has no script. Not over
// what was typed or ticked.
(function () {
  const wait = document.querySelector("[data-await]");
  if (!wait) return;
  window.kontorLive.poll({
    view: wait,
    url: location.href,
    read: async (res) => new DOMParser().parseFromString(await res.text(), "text/html"),
    see: (next) => {
      if (next.querySelector("[data-await]") || window.kontorLive.dirty(document.getElementById("view"))) return true;
      wait.querySelector("a").click();
      return false;
    },
  });
})();
