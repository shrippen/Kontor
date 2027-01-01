package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	// builderPath answers the builder, builderForm takes its form.
	builderPath = "/einstellungen/pfade/bausteine"
	builderForm = "/einstellungen/pfade"
	// slowAnswer leaves time to act before the builder is answered.
	slowAnswer = 2 * time.Second

	// builderRules are two rules with a condition and the last one; its
	// second line is year, album and disc.
	builderRules = "rules:\n  - when: {albumtypes: soundtrack}\n    path: Soundtracks/$album/$title\n  - when: {comp: '1'}\n    path: Sampler/$album/$title\n  - path: $albumartist/$year$album$disc/$title\n"
)

// builderSite serves the page of the rules; its answers to the builder can be
// made to fail or to take long, and what the form posts is kept.
type builderSite struct {
	server     *httptest.Server
	fail, slow atomic.Bool

	mu     sync.Mutex
	posted []url.Values
}

func newBuilderSite(t *testing.T) *builderSite {
	t.Helper()
	d := testkit.Database(t)
	site := &builderSite{server: serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t)))}
	inner := site.server.Config.Handler
	site.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == builderForm {
			body, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(body))
			site.mu.Lock()
			site.posted = append(site.posted, form)
			site.mu.Unlock()
			r.Body = io.NopCloser(strings.NewReader(string(body)))
		}
		if r.URL.Path == builderPath && site.slow.Load() {
			time.Sleep(slowAnswer)
		}
		if r.URL.Path == builderPath && site.fail.Load() {
			http.Error(w, "gone", http.StatusInternalServerError)
			return
		}
		inner.ServeHTTP(w, r)
	})
	return site
}

func (s *builderSite) sentRules() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, form := range s.posted {
		out = append(out, form.Get("regeln"))
	}
	return out
}

// onceMore presses "once more" after an answer that did not come.
const onceMore = `document.querySelector("[data-again]").click()`

const builderText = `document.querySelector("textarea[name=regeln]").value`

// open shows the builder of the text.
func (s *builderSite) open(t *testing.T, text string) *chromeTab {
	t.Helper()
	b := signedIn(t, s.server, builderForm)
	b.wait(`window.kontorPath && document.querySelector("textarea[name=regeln]")`)
	const grid = `document.querySelector("[data-path-builder] .pb-grid")`
	b.wait(grid) // that of the text of the page
	b.eval(`window.first = ` + grid + `; const area = document.querySelector("textarea[name=regeln]"); area.value = ` + strconv.Quote(text) + `; area.dispatchEvent(new Event("input", {bubbles: true}))`)
	b.wait(grid + ` !== window.first`)
	return b
}

func keyed(key string) string { return `document.querySelector('[data-key="` + key + `"]')` }

// click clicks a control of the builder, shown or not.
func (b *chromeTab) click(key string) {
	b.t.Helper()
	b.wait(keyed(key))
	b.eval(keyed(key) + `.click()`)
}

// retype puts text at the end of a field, as typing does.
func (b *chromeTab) retype(key, text string) {
	b.t.Helper()
	b.eval(`{ const el = ` + keyed(key) + `; el.focus(); el.setSelectionRange(el.value.length, el.value.length); }`)
	b.call("Input.insertText", map[string]any{"text": text})
}

// A suggestion is not taken by leaving the line with Tab, or by Enter.
func TestBuilderSuggestInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	for _, key := range []struct {
		name string
		code int
	}{{"Tab", 9}, {"Enter", 13}} {
		b := site.open(t, builderRules)
		b.click("mode-2")
		b.eval(keyed("path-2") + `.value = "x/"`)
		b.retype("path-2", "$album")
		b.wait(keyed("path-2") + `.getAttribute("aria-expanded") === "true"`)
		b.key(key.name, key.code, false)
		if got := b.eval(keyed("path-2") + `.value`); got != "x/$album" {
			t.Errorf("%s made %q of x/$album", key.name, got)
		}
	}
}

// Sent right after a change, the form has it; if the builder gets no answer,
// nothing is sent.
func TestBuilderSubmitInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	const try = `[...document.querySelectorAll("button")].find((el) => el.textContent.trim() === "Ausprobieren").click()`
	change := func(b *chromeTab) {
		b.click("b-2-0-0")
		b.eval(`const el = ` + keyed("a-2-0-0-case") + `; el.value = "upper"; el.dispatchEvent(new Event("change", {bubbles: true})); ` + try)
		time.Sleep(2 * slowAnswer)
	}

	b := site.open(t, builderRules)
	site.slow.Store(true)
	change(b)
	if got := site.sentRules(); len(got) != 1 || !strings.Contains(got[0], "%upper{$albumartist}") {
		t.Errorf("sent right after the change: %q", got)
	}

	site.slow.Store(false)
	b = site.open(t, builderRules)
	site.fail.Store(true)
	change(b)
	if got := site.sentRules(); len(got) != 1 {
		t.Errorf("sent although the builder failed: %q", got[1:])
	}
}

// A click that begins while a typed field is still unsent is not lost to the
// new builder.
func TestBuilderClickInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: a - $album/$title\n")
	b.click("b-0-0-0")
	b.retype("a-0-0-0-text", "x")

	b.pointer("mousePressed", keyed("b-0-0-1"))
	time.Sleep(slowAnswer / 2) // the field is left, its answer comes
	b.pointer("mouseReleased", keyed("b-0-0-1"))
	time.Sleep(slowAnswer / 2)
	if got := b.eval(keyed("b-0-0-1") + `.getAttribute("aria-expanded")`); got != "true" {
		t.Errorf("the block is not open: %v", got)
	}
}

// What is done while the answer is not there or does not come never hits
// another block or rule than the one shown.
func TestBuilderLateAnswerInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)

	// After a failed "remove" a second one removes no neighbour; once more does
	// the first.
	b.click("b-2-1-0")
	site.fail.Store(true)
	b.click("a-2-1-0-remove")
	b.wait(`document.querySelector("[data-lost-said]")`)
	b.click("a-2-1-0-remove")
	time.Sleep(slowAnswer / 2)
	site.fail.Store(false)
	b.eval(onceMore)
	b.wait(builderText + `.includes("$albumartist/$album$disc/$title")`)
	if got := b.eval(`document.activeElement.dataset.key`); got != "plus-2-1" {
		t.Errorf("once more leaves the focus at %v", got)
	}

	// A second "remove rule" before the answer removes no further one.
	site.slow.Store(true)
	b.click("remove-0")
	b.click("remove-0")
	time.Sleep(2 * slowAnswer)
	if got, _ := b.eval(builderText).(string); !strings.Contains(got, "Sampler") || strings.Contains(got, "Soundtracks") {
		t.Errorf("after two clicks on the first rule: %s", got)
	}
}

// What is typed after a failed "remove" was done again lands in the block shown.
func TestBuilderTypeAfterFailInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, "rules:\n  - path: $year - $album/$title\n")
	b.click("b-0-0-0")
	site.fail.Store(true)
	b.click("a-0-0-0-remove")
	b.wait(`document.querySelector("[data-lost-said]")`)

	site.fail.Store(false)
	b.eval(onceMore)
	b.wait(builderText + `.includes("path: ' - $album/$title'")`)
	b.click("b-0-0-0")
	b.retype("a-0-0-0-text", "(")
	b.wait(builderText + `.includes(" - ($album/$title")`)
}

// "Once more" after typing failed goes back to the field, not to an action done
// before.
func TestBuilderAgainFocusInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	b.click("remove-0") // done: the focus goes to "+ rule"
	b.wait(`document.activeElement.dataset.key === "rule-add"`)
	site.fail.Store(true)
	b.retype("ch-0-comp", "2")
	b.wait(`document.querySelector("[data-lost-said]")`)

	site.fail.Store(false)
	b.eval(onceMore)
	b.wait(`!document.querySelector("[data-again]")`)
	if got := b.eval(`document.activeElement.dataset.key ?? ""`); got != "ch-0-comp" {
		t.Errorf("the focus is at %q", got)
	}
}

// "+ rule" in an empty text gives the one rule no condition; one the last rule
// has is shown and can be removed.
func TestBuilderLastRuleInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, "rules: []\n")
	b.click("rule-add")
	b.wait(builderText + `.includes("path:")`)
	if got, _ := b.eval(builderText).(string); strings.Contains(got, "when") {
		t.Errorf("a condition for the only rule: %s", got)
	}

	b = site.open(t, "rules:\n  - when: {comp: '1'}\n    path: $album/$title\n")
	b.click("cr-0-comp")
	b.wait(`!` + builderText + `.includes("when")`)
}

// The blocks are Kante's, not chips of Kontor's own, and a finger finds them.
func TestBuilderBlocksInBrowser(t *testing.T) {
	demand(t)
	const finger = 44 // px
	b := newBuilderSite(t).open(t, builderRules)
	b.window(390, 844)
	if got := b.eval(keyed("b-2-1-0") + `.matches(".path-blocks > button:not(.btn)")`); got != true {
		t.Error("the block is not one of Kante")
	}
	if got, _ := b.eval(keyed("b-2-1-0") + `.getBoundingClientRect().height`).(float64); got < finger {
		t.Errorf("the block is %v px high", got)
	}
}

// lockedBuilder has "remove rule" under way, with the focus in a typed field.
func lockedBuilder(t *testing.T) *chromeTab {
	t.Helper()
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	b.eval(keyed("ch-0-albumtypes") + `.focus()`)
	site.slow.Store(true)
	b.click("remove-1")
	return b
}

// A composed input, which no one can refuse, changes nothing while the builder
// is locked.
func TestBuilderComposeInBrowser(t *testing.T) {
	demand(t)
	b := lockedBuilder(t)
	b.call("Input.imeSetComposition", map[string]any{"text": "ü", "selectionStart": 1, "selectionEnd": 1})
	if got := b.eval(keyed("ch-0-albumtypes") + `.value`); got != "soundtrack" {
		t.Errorf("the locked field says %q", got)
	}
	time.Sleep(2 * slowAnswer)
	if got, _ := b.eval(builderText).(string); strings.Contains(got, "ü") || strings.Contains(got, "Sampler") {
		t.Errorf("after the answer: %s", got)
	}
}

// A browser that goes back fills in what was typed without a word, maybe while
// the builder is asked about the text of the server: the answer leaves it.
func TestBuilderFilledInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	site.slow.Store(true)
	b.click("remove-1")
	const filled = "rules:\\n  - path: filled/$title\\n"
	b.eval(builderText + ` = "` + filled + `"`)
	b.wait(keyed("path-0") + `?.value === "filled/$title"`)
	if got, _ := b.eval(builderText).(string); !strings.Contains(got, "filled/") {
		t.Errorf("the text says %q", got)
	}
}

// What was typed and not yet taken over counts as typed, so that the page is not
// swapped over it (kontorLive.dirty); a composed input in the locked builder
// takes back to it.
func TestBuilderTypedGuardsInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	b.wait(`window.kontorLive && window.kontorLive.dirty`)
	site.slow.Store(true)
	const dirty = `window.kontorLive.dirty(document.querySelector("[data-path-builder]"))`
	if b.eval(dirty) != false {
		t.Fatal("typed before anything was")
	}
	b.eval(`{ const el = ` + keyed("ch-0-albumtypes") + `; el.focus(); el.value = "live"; el.dispatchEvent(new InputEvent("input", {bubbles: true})); }`)
	if b.eval(dirty) != true {
		t.Error("what was typed does not count")
	}
	b.click("remove-1")
	b.call("Input.imeSetComposition", map[string]any{"text": "ü", "selectionStart": 1, "selectionEnd": 1})
	if got := b.eval(keyed("ch-0-albumtypes") + `.value`); got != "live" {
		t.Errorf("the locked field says %q", got)
	}
}

// The locked builder swallows only the keys that would act on it.
func TestBuilderLockedKeysInBrowser(t *testing.T) {
	demand(t)
	b := lockedBuilder(t)
	for _, key := range []struct {
		event     string
		swallowed bool
	}{
		{`{key: "a"}`, true}, {`{key: " "}`, true}, {`{key: "Enter"}`, true}, {`{key: "ArrowDown"}`, true},
		{`{key: "Backspace"}`, true}, {`{key: "Delete"}`, true}, {`{key: "Escape"}`, true},
		{`{key: "Tab"}`, false}, {`{key: "F5"}`, false}, {`{key: "r", ctrlKey: true}`, false},
		{`{key: "l", metaKey: true}`, false}, {`{key: "ArrowLeft", altKey: true}`, false},
	} {
		got := b.eval(`!` + keyed("ch-0-albumtypes") + `.dispatchEvent(new KeyboardEvent("keydown", {bubbles: true, cancelable: true, ...` + key.event + `}))`)
		if got != key.swallowed {
			t.Errorf("%s swallowed: %v", key.event, got)
		}
	}
}

// "As text" shows what was typed in a block before, and keeps it.
func TestBuilderModeInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, "rules:\n  - path: a - $album/$title\n")
	b.click("b-0-0-0")
	b.retype("a-0-0-0-text", "X")
	b.wait(builderText + `.includes("a - X$album")`)
	site.slow.Store(true)
	b.click("mode-0")
	b.wait(`!` + keyed("path-0") + `.closest("[data-view]").hidden`)
	b.retype("path-0", " Y")
	b.wait(builderText + `.includes("a - X$album/$title Y")`)
}

// After a change of the text the builder takes nothing until it knows the new
// rules; without an answer it says so and can be asked again.
func TestBuilderTextLocksInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, builderRules)
	site.fail.Store(true)
	b.eval(`{ const el = document.querySelector("textarea[name=regeln]"); el.value = el.value.replace("Sampler", "Mixed"); el.dispatchEvent(new Event("input", {bubbles: true})); }`)
	b.eval(keyed("ch-0-albumtypes") + `.focus()`)
	b.call("Input.insertText", map[string]any{"text": "ZZ"})
	if got := b.eval(keyed("ch-0-albumtypes") + `.value`); got != "soundtrack" {
		t.Errorf("the field takes %q", got)
	}
	b.wait(`document.querySelector("[data-again]")`)
	b.eval(`scrollTo(0, document.querySelector("[data-rule='2']").getBoundingClientRect().top + scrollY)`)
	if got := b.eval(`{ const at = document.querySelector("[data-again]").getBoundingClientRect(); document.elementFromPoint(at.x + 5, at.y + 5)?.matches("[data-again]") }`); got != true {
		t.Error("the way on is out of sight")
	}
	if got, _ := b.eval(`getComputedStyle(document.querySelector(".pb-grid")).opacity`).(string); got == "1" {
		t.Error("the locked builder looks usable")
	}
	if got := b.eval(`document.querySelector("textarea[name=regeln]").readOnly`); got != false {
		t.Error("the text is locked as well")
	}

	site.fail.Store(false)
	b.eval(onceMore)
	b.wait(`!document.querySelector("[data-again]")`)
	b.click("remove-0")
	b.wait(`!` + builderText + `.includes("Soundtracks")`)
	if got, _ := b.eval(builderText).(string); !strings.Contains(got, "Mixed") {
		t.Errorf("the text is %s", got)
	}
}

// A change that waits for its answer counts as typed: the page is not swapped
// over it, and the text takes nothing that would undo it.
func TestBuilderPendingGuardsInBrowser(t *testing.T) {
	demand(t)
	b := lockedBuilder(t)
	b.wait(`window.kontorLive && window.kontorLive.dirty`)
	if b.eval(`window.kontorLive.dirty(document.getElementById("view"))`) != true {
		t.Error("the page would be swapped")
	}
	if b.eval(`document.querySelector("textarea[name=regeln]").readOnly`) != true {
		t.Error("the text can be written in")
	}
	b.wait(`!` + builderText + `.includes("Sampler")`)
	if b.eval(`document.querySelector("textarea[name=regeln]").readOnly`) != false {
		t.Error("the text stays locked")
	}
}

// The answer to what was typed leaves the field gone to alone: its cursor, and
// a choice that is open.
func TestBuilderCursorInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - when: {albumtypes: soundtrack, comp: abc}\n    path: $album/$title\n  - path: $year/$title\n")
	b.eval(`window.choice = ` + keyed("cf-0-comp"))
	b.retype("ch-0-albumtypes", "X")
	b.eval(`{ const el = ` + keyed("ch-0-comp") + `; el.focus(); el.setSelectionRange(1, 2); }`)
	b.wait(builderText + `.includes("soundtrackX")`)
	time.Sleep(slowAnswer / 4)
	b.call("Input.insertText", map[string]any{"text": "Z"})
	b.wait(builderText + `.includes("aZc")`)
	if b.eval(`window.choice.isConnected`) != true {
		t.Error("an open choice would have closed")
	}

	b.retype("ch-0-albumtypes", "Y")
	b.key("Enter", 13, false)
	b.wait(builderText + `.includes("soundtrackXY")`)
	time.Sleep(slowAnswer / 4)
	b.call("Input.insertText", map[string]any{"text": "W"})
	b.wait(builderText + `.includes("soundtrackXYW")`)
}

// A block moved beside a text is one with it, and that one is open.
func TestBuilderTextsJoinInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: a $year b/$title\n")
	b.click("b-0-0-2")
	b.click("a-0-0-2-left")
	b.wait(builderText + `.includes("a  b$year/$title")`)
	b.wait(keyed("b-0-0-0") + `.getAttribute("aria-expanded") === "true"`)
	if got := b.eval(keyed("b-0-0-1") + `.getAttribute("aria-expanded")`); got != "false" {
		t.Error("the year is open")
	}
}

// Emptied or taken apart, a block gives the others another place: what opens is
// still what was clicked.
func TestBuilderPlacesInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	for name, step := range map[string]struct{ path, field, value, click, open, label string }{
		"emptied":     {"x - $year$album$disc/$title", "text", "", "b-0-0-1", "b-0-0-0", "Jahr"},
		"last":        {"x - $year$album$disc/$title", "text", "", "b-0-0-3", "b-0-0-2", "Disc"},
		"taken apart": {"%if{$year,a,b}$album/$title", "raw", "$year - ", "b-0-0-1", "b-0-0-2", "Album"},
		"texts meet":  {"a%if{$year,a,b}b$album/$title", "raw", "", "b-0-0-3", "b-0-0-1", "Album"},
	} {
		t.Run(name, func(t *testing.T) {
			b := site.open(t, "rules:\n  - path: '"+step.path+"'\n")
			at := "0-0-0"
			if name == "texts meet" {
				at = "0-0-1"
			}
			b.click("b-" + at)
			b.eval(`{ const el = ` + keyed("a-"+at+"-"+step.field) + `; el.focus(); el.value = ` + strconv.Quote(step.value) + `; el.dispatchEvent(new InputEvent("input", {bubbles: true})); }`)
			b.click(step.click)
			b.wait(keyed(step.open) + `?.getAttribute("aria-expanded") === "true" && ` + keyed(step.open) + `.textContent.includes("` + step.label + `")`)
			if got := b.eval(`document.activeElement.dataset.key`); got != step.open {
				t.Errorf("the focus is at %v", got)
			}
		})
	}
}

// Without its condition a field stands beside its texts: it stays open.
func TestBuilderUncheckInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: '$albumartist/%if{$year,[$year] }$album/$title'\n")
	b.click("b-0-1-0")
	b.click("a-0-1-0-cond")
	b.wait(builderText + `.includes("/[$year] $album")`)
	b.wait(keyed("b-0-1-1") + `.getAttribute("aria-expanded") === "true" && ` + keyed("b-0-1-1") + `.textContent.includes("Jahr")`)
}

// A fault of a line goes with what made it.
func TestBuilderFaultGoesInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: '%foo{$album}/$title'\n")
	b.click("b-0-0-0")
	b.wait(`document.querySelector("[data-line] .callout")`)
	b.eval(`{ const el = ` + keyed("a-0-0-0-raw") + `; el.value = "$album"; el.dispatchEvent(new InputEvent("input", {bubbles: true})); }`)
	b.wait(`!document.querySelector("[data-line] .callout")`)
}

// The divider of folders cannot be in a text: the field does not take it.
func TestBuilderDividerInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: a $album/$title\n")
	b.click("b-0-0-0")
	b.retype("a-0-0-0-text", "C/D")
	b.wait(builderText + `.includes("a CD$album/$title")`)
	if got := b.eval(keyed("a-0-0-0-text") + `.value`); got != "a CD" {
		t.Errorf("the field says %q", got)
	}
}

// As text, a field goes to the end of the line, and can be chosen twice.
func TestBuilderTextAddInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, "rules:\n  - path: $album/$title\n")
	b.click("mode-0")
	for _, want := range []string{"$title$genre", "$title$genre$genre"} {
		b.eval(`{ const el = ` + keyed("more-path-0") + `; el.value = "field:genre"; el.dispatchEvent(new Event("change", {bubbles: true})); }`)
		b.wait(builderText + `.includes("` + want + `")`)
		if got := b.eval(keyed("more-path-0") + `.value`); got != "" {
			t.Errorf("the choice stays at %v", got)
		}
	}
}

// A change the builder cannot make is not taken for made: nothing is sent.
func TestBuilderRefusedInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	b := site.open(t, "rules:\n  - &r {when: {comp: '1'}, path: a/$title}\n  - <<: *r\n    path: b/$title\n  - path: c/$title\n")
	b.click("remove-0")
	b.eval(`[...document.querySelectorAll("button")].find((el) => el.textContent.trim() === "Ausprobieren").click()`)
	b.wait(`document.querySelector('[data-live="wrong"] .callout')`)
	time.Sleep(slowAnswer / 2)
	if got := site.sentRules(); len(got) != 0 {
		t.Errorf("sent without the change: %q", got)
	}
}

// A page swapped while the form waits for the builder ends the asking, and
// nothing is sent.
func TestBuilderSwapInBrowser(t *testing.T) {
	demand(t)
	site := newBuilderSite(t)
	asked := counted(site.server)
	b := site.open(t, builderRules)
	b.wait(`window.kontorShow`)

	// With the player shown, links swap the page.
	b.eval(`document.getElementById("player").hidden = false`)
	site.slow.Store(true)
	b.click("remove-1")
	b.eval(`[...document.querySelectorAll("button")].find((el) => el.textContent.trim() === "Ausprobieren").click()`)
	b.eval(`document.querySelector('.nav-links a[href="/wartung"]').click()`)
	b.wait(`location.pathname === "/wartung"`)
	time.Sleep(slowAnswer)

	before := asked.of("POST " + builderPath)
	time.Sleep(2 * slowAnswer)
	if after := asked.of("POST " + builderPath); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}
	if got := site.sentRules(); len(got) != 0 {
		t.Errorf("sent from the page left: %q", got)
	}
}
