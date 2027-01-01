package web_test

import "testing"

// builderMarks is what the builder shows of its lock.
const builderMarks = `(() => {
	const root = document.querySelector("[data-path-builder]");
	return [
		root.hasAttribute("data-unsaved") && "unsaved",
		root.hasAttribute("data-locked") && "locked",
		root.hasAttribute("aria-busy") && "busy",
		document.querySelector("textarea[name=regeln]").readOnly && "readonly",
	].filter(Boolean).join(" ");
})()`

// Each state of the lock shows its marks, with an answer on its way and
// without one.
func TestBuilderLockMarksInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	const (
		write = `{ const el = document.querySelector("textarea[name=regeln]"); el.value += " "; el.dispatchEvent(new Event("input", {bubbles: true})); }`
		note  = `document.querySelector("[data-lost-said]")`
	)
	marked := func(step, want string) {
		t.Helper()
		if got := b.eval(builderMarks); got != want {
			t.Errorf("%s: %q, not %q", step, got, want)
		}
	}
	shown := func() { t.Helper(); b.wait(builderMarks + ` === ""`) }
	lost := func() { t.Helper(); b.wait(note + ` && !document.querySelector("[aria-busy]")`) }

	shown()
	site.slow.Store(true)
	b.retype("ch-0-albumtypes", "X")
	marked("typed", "unsaved readonly")
	shown()
	b.click("remove-1")
	marked("changing", "unsaved locked busy readonly")
	shown()
	b.eval(write)
	marked("reading", "locked busy")
	shown()

	site.slow.Store(false)
	site.fail.Store(true)
	b.retype("ch-0-albumtypes", "Y")
	lost()
	marked("typed, lost", "unsaved")
	site.fail.Store(false)
	b.eval(onceMore)
	shown()

	site.fail.Store(true)
	b.click("remove-0")
	lost()
	marked("changing, lost", "unsaved locked")
	b.eval(write)
	b.wait(builderMarks + ` === "locked"`)
}
