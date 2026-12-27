"""What a screen reader would see (the accessibility tree) and layout faults."""
from qacdp import CdpError

SILENT = {"none", "generic", "InlineTextBox", "LineBreak", "presentation"}
INTERACTIVE = {"button", "link", "textbox", "searchbox", "combobox", "checkbox", "radio", "switch", "slider",
               "spinbutton", "tab", "menuitem", "listbox", "option", "DisclosureTriangle"}
SHOWN = INTERACTIVE | {"heading", "alert", "status", "dialog", "img", "StaticText"}

# Geometry only; names come from the accessibility tree.
LAYOUT_JS = r"""(() => {
  const wide = document.documentElement.clientWidth, out = [];
  const label = e => `<${e.tagName.toLowerCase()}> "${(e.innerText || e.value || e.getAttribute('aria-label') || '')
      .trim().replace(/\s+/g, ' ').slice(0, 60)}"`;
  const place = r => `[${Math.round(r.x)},${Math.round(r.y)} ${Math.round(r.width)}x${Math.round(r.height)}]`;
  const seen = e => { const r = e.getBoundingClientRect(), s = getComputedStyle(e);
      return r.width > 1 && r.height > 1 && s.visibility !== 'hidden' && s.opacity !== '0'
          && !(e.closest('details:not([open])') && !e.closest('summary')); };
  const scrolled = e => { for (let p = e.parentElement; p; p = p.parentElement) {
      if (/(auto|scroll)/.test(getComputedStyle(p).overflowX)) return true; } return false; };
  const controls = [...document.querySelectorAll('a[href],button,input:not([type=hidden]),select,textarea,summary')]
      .filter(seen);
  for (const e of [...controls, ...document.querySelectorAll('h1,h2,h3,p,li,td,th,span,label')].filter(seen)) {
      const r = e.getBoundingClientRect(), s = getComputedStyle(e);
      if ((r.right > wide + 2 || r.left < -2) && !scrolled(e) && s.position !== 'fixed') {
          out.push(`outside window: ${label(e)} ${place(r)}`); }
      if (e.scrollWidth > e.clientWidth + 2 && /(hidden|clip)/.test(s.overflowX) && e.clientWidth > 1) {
          out.push(`text cut off: ${label(e)} ${place(r)}`); }
  }
  // Controls on top of each other, unless one holds the other or one stays put while the page scrolls.
  const pinned = e => { for (let p = e; p; p = p.parentElement) {
      if (/(fixed|sticky)/.test(getComputedStyle(p).position)) return true; } return false; };
  controls.forEach((a, i) => controls.slice(i + 1).forEach(b => {
      const x = a.getBoundingClientRect(), y = b.getBoundingClientRect();
      const w = Math.min(x.right, y.right) - Math.max(x.left, y.left);
      const h = Math.min(x.bottom, y.bottom) - Math.max(x.top, y.top);
      if (w > 2 && h > 2 && !a.contains(b) && !b.contains(a) && pinned(a) === pinned(b)) {
          out.push(`overlap: ${label(a)} ${place(x)} / ${label(b)} ${place(y)}`); }
  }));
  return out;
})()"""


class Node:
    def __init__(self, raw, depth):
        self.role = raw.get("role", {}).get("value", "")
        self.name = str(raw.get("name", {}).get("value", "")).strip()
        self.value = str(raw.get("value", {}).get("value", ""))
        self.backend = raw.get("backendDOMNodeId")
        self.depth = depth


def nodes(page):
    """The tree as a list in reading order, without what says nothing."""
    raw = page.call("Accessibility.getFullAXTree").get("nodes", [])
    by_id = {n["nodeId"]: n for n in raw}
    found = []

    def visit(number, depth, above):
        entry = by_id.get(number)
        if entry is None:
            return
        node = Node(entry, depth)
        quiet = entry.get("ignored") or node.role in SILENT
        # A text that only repeats the name of its button says nothing.
        echo = node.role == "StaticText" and node.name.casefold() == above.casefold()
        if not quiet and not echo and depth > 0:
            found.append(node)
        for child in entry.get("childIds", []):
            visit(child, depth if quiet else depth + 1, above if quiet else node.name)

    if raw:
        visit(raw[0]["nodeId"], 0, "")
    return found


def box(page, node):
    """(x, y, width, height) in picture pixels, or None."""
    if not node.backend:
        return None
    try:
        quads = page.call("DOM.getContentQuads", {"backendNodeId": node.backend}).get("quads")
    except CdpError:
        return None
    if not quads:
        return None
    xs, ys = quads[0][0::2], quads[0][1::2]
    return round(min(xs)), round(min(ys)), round(max(xs) - min(xs)), round(max(ys) - min(ys))


def describe(page, node):
    place = box(page, node)
    at = f" [{place[0]},{place[1]} {place[2]}x{place[3]}]" if place else ""
    value = f" = '{node.value}'" if node.value else ""
    return f"{node.role} '{node.name}'{value}{at}"


def tree(page):
    return "\n".join("  " * (n.depth - 1) + describe(page, n)
                     for n in nodes(page) if n.role in SHOWN and (n.name or n.role in INTERACTIVE))


def find(page, name, role, contains):
    def fits(node):
        if role and node.role.lower() != role.lower():
            return False
        # Case aside: the style sheet writes many names in capitals, and so does the tree.
        wanted, there = name.casefold(), node.name.casefold()
        return wanted in there if contains else wanted == there

    return [n for n in nodes(page) if fits(n)]


def layout(page):
    found = page.call("Runtime.evaluate", {"expression": LAYOUT_JS, "returnByValue": True})
    faults = found["result"]["value"]
    faults += [f"no name: {describe(page, n)}" for n in nodes(page)
               if n.role in INTERACTIVE and not n.name and box(page, n)]
    return "\n".join(faults)
