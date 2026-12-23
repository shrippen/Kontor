// The bookmarklet brings an album of VGMdb behind the "#": show it, and put
// it into the form for the owner to send.
(function () {
  const form = document.querySelector("[data-vgmdb]");
  if (!form || location.hash.length < 2) return;
  let album;
  try {
    const text = decodeURIComponent(location.hash.slice(1));
    album = JSON.parse(text);
    form.elements.daten.value = text;
  } catch (e) {
    return;
  }
  const titles = [...new Set(Object.values(album.titles || {}))].filter(Boolean);
  form.querySelector("[data-vgmdb-title]").textContent = titles.join(" · ");
  form.hidden = false;
  document.querySelector("[data-vgmdb-help]").hidden = true;
  history.replaceState(null, "", location.pathname);
})();
