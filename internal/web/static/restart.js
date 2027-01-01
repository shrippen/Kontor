// The page after saving the settings: it waits until Kontor has started anew,
// told by another "boot", and leads back to them. An answer that fails is the
// restart itself.
{
  const ASK_MS = 1500, LATE_MS = 60000;

  const box = document.querySelector("[data-boot]");
  const began = Date.now();

  async function look() {
    if (!box?.isConnected) return;
    box.querySelector("[data-boot-late]").hidden = Date.now() - began < LATE_MS;
    try {
      const res = await fetch("/einstellungen/start", { cache: "no-store", signal: AbortSignal.timeout(ASK_MS * 4) });
      // Signed out, e.g. by the new settings: the page says what to do.
      if (res.redirected) return location.assign("/einstellungen");
      if (res.ok && (await res.json()).boot !== box.dataset.boot) return location.assign("/einstellungen");
    } catch {
      // it is on its way down or up
    }
    setTimeout(look, ASK_MS);
  }

  setTimeout(look, ASK_MS);
}
