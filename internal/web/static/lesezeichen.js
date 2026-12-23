kontor => {
  // Runs on the page of an album at VGMdb and hands what it shows to Kontor,
  // behind the "#": that part of an address is sent to no server.
  const bare = el => [...el.childNodes].filter(n => n.nodeName !== "EM").map(n => n.textContent).join("").trim();
  const shown = el => el.innerText.replace(/\s+/g, " ").trim();
  if (!/(^|\.)vgmdb\.net$/.test(location.hostname) || !/^\/album\/\d+/.test(location.pathname)) {
    alert("Kontor: vgmdb.net/album/…");
    return;
  }

  const titles = {};
  document.querySelectorAll("h1 .albumtitle").forEach(el => { titles[el.lang] = bare(el); });

  const info = {};
  const table = document.querySelector("#album_infobit_large");
  for (const row of table ? table.rows : []) {
    if (row.cells.length < 2) continue;
    // A number with other printings is a link with a hidden menu beside it.
    info[shown(row.cells[0])] = shown(row.cells[1].querySelector("#childbrowse a") || row.cells[1]);
  }

  const lists = [...document.querySelectorAll("#tlnav a[rel]")].map(tab => ({
    language: tab.textContent.trim(),
    discs: [...document.querySelectorAll("#" + CSS.escape(tab.rel) + " table.role")].map(disc =>
      [...disc.rows].filter(row => row.cells.length > 1).map(row => row.cells[1].textContent.replace(/\s+/g, " ").trim())),
  }));

  const to = kontor + "#" + encodeURIComponent(JSON.stringify({ url: location.href, titles, info, lists }));
  if (!open(to)) location.href = to;
}
