package web

import (
	"slices"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
)

// ready is a folder of the music whose preview a click would store.
func ready(folder string, change func(*inbox.Result)) inbox.Result {
	r := inbox.Result{Found: model.Found{Folder: folder, Damaged: []model.Damaged{}, Candidates: []model.Candidate{{Title: "x", Match: 99}}}, Sure: true, Askable: true, PlanID: 1}
	if change != nil {
		change(&r)
	}
	return r
}

// The one button for all takes only albums nothing is wrong with; each other
// says why, the most serious as its label.
func TestInboxAtOnce(t *testing.T) {
	cut := []model.Damaged{{File: "1.flac", What: model.Cut}}
	two := []model.Group{{Name: "a"}, {Name: "b"}}
	list := listOf([]inbox.Result{
		ready("preview/clean", nil),
		ready("preview/other", nil),
		ready("preview/cut", func(r *inbox.Result) { r.Damaged = cut }),
		ready("preview/mixed", func(r *inbox.Result) { r.Albums = two }),
		ready("preview/twice", func(r *inbox.Result) { r.There = &inbox.There{Folder: "Bo/x", Kind: inbox.ThereRelease} }),
		ready("preview/joins", func(r *inbox.Result) {
			r.There, r.Joins = &inbox.There{Folder: "Bo/x", Kind: inbox.ThereRelease}, "Bo/x"
		}),
		ready("preview/inplace", func(r *inbox.Result) { r.There = &inbox.There{Folder: "Bo/x"} }),
		ready("preview/replaces", func(r *inbox.Result) { r.There, r.Replaces = &inbox.There{Folder: "Bo/x"}, "Bo/x" }),
		ready("preview/short", func(r *inbox.Result) { r.Candidates[0].Missing = 2 }),
		ready("preview/again", func(r *inbox.Result) { r.Problem = "import: input/output error" }),
		ready("preview/taken", func(r *inbox.Result) { r.Problem, r.Existing = "import: taken", "Bo/x" }),
		ready("preview/unnamed", func(r *inbox.Result) { r.Candidates, r.Problem = nil, "the tags name no album or no artist" }),
		ready("preview/unchecked", func(r *inbox.Result) { r.Damaged = nil }),
		ready("preview/undone", func(r *inbox.Result) { r.Import = model.StateUndone }),
		ready("preview/all", func(r *inbox.Result) {
			r.Damaged, r.Albums, r.There, r.Import = cut, two, &inbox.There{Folder: "Bo/x", Kind: inbox.ThereNames}, model.StateUndone
		}),
	}, nil, artAll)

	if want := []string{"1:preview/clean", "1:preview/other"}; !slices.Equal(list.Picks, want) {
		t.Errorf("at once: %v, want %v", list.Picks, want)
	}
	labels := map[string]rowLabel{
		"preview/clean":     {"inbox.label.ready", "ok"},
		"preview/cut":       {"inbox.label.damaged", "warn"},
		"preview/mixed":     {"inbox.label.mixed", "warn"},
		"preview/twice":     {"inbox.label.there", "warn"},
		"preview/replaces":  {"inbox.label.replaces", "warn"},
		"preview/undone":    {"inbox.import.undone", "off"},
		"preview/short":     {"inbox.label.lacking", "warn"},
		"preview/inplace":   {"inbox.label.taken", "warn"},
		"preview/joins":     {"inbox.label.joins", "warn"},
		"preview/unchecked": {"inbox.label.unchecked", "warn"},
		"preview/again":     {"inbox.label.tried", "warn"},
		"preview/taken":     {"inbox.label.taken", "warn"},
		"preview/unnamed":   {"inbox.problem", "warn"}, // nothing was tried
		"preview/all":       {"inbox.label.damaged", "warn"},
	}
	for _, row := range list.Ready {
		want, named := labels[row.Music.Folder]
		if got := row.Label(); named && got != want {
			t.Errorf("%s: label %v, want %v", row.Music.Folder, got, want)
		}
	}

	var page strings.Builder
	data := inboxView{Results: []inbox.Result{*list.Ready[len(list.Ready)-1].Music}}
	if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: data}); err != nil {
		t.Fatal(err)
	}
	row, _, _ := strings.Cut(page.String(), "<details")
	for _, want := range []string{">beschädigt</span>", "mehrere Alben", "doppelt", "zurückgenommen"} {
		if !strings.Contains(row, want) {
			t.Errorf("the row does not say %q:\n%s", want, row)
		}
	}
}

// What went wrong is said by the label; its raw text stands only behind the
// button.
func TestInboxRowNoRawText(t *testing.T) {
	for raw, r := range map[string]inbox.Result{
		"import: input/output error": ready("preview/again", func(r *inbox.Result) { r.Problem = "import: input/output error" }),
		"import: taken":              ready("preview/taken", func(r *inbox.Result) { r.Problem, r.Existing = "import: taken", "Bo/x" }),
		"the tags name no album":     ready("preview/unnamed", func(r *inbox.Result) { r.Candidates, r.Problem = nil, "the tags name no album" }),
	} {
		var page strings.Builder
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
			t.Fatal(err)
		}
		row, behind, _ := strings.Cut(page.String(), "<details class=\"actions\"")
		if strings.Contains(row, raw) || !strings.Contains(behind, raw) || strings.Contains(row, ">Problem</span>") != (r.Candidates == nil) {
			t.Errorf("%s: the row says:\n%s", r.Folder, row)
		}
		if r.Candidates == nil && strings.Contains(row, "letzter Versuch") {
			t.Errorf("%s: nothing was tried:\n%s", r.Folder, row)
		}
	}
}

// An import nobody is at says in its row that the owner has to act.
func TestInboxHungLabel(t *testing.T) {
	for _, state := range []model.ChangeState{model.StateRunning, model.StateReverting} {
		row := inboxRow{Music: &inbox.Result{Found: model.Found{Folder: "auto/x"}, Import: state}}
		if got := row.Label(); got.Key != "inbox.label.hung" {
			t.Errorf("%s: label %v", state, got)
		}
	}
}

// No text of the inbox or a book sends the reader up or down: what it meant
// may stand elsewhere.
func TestInboxNoDirections(t *testing.T) {
	keys := []string{"inbox.readonly", "inbox.blocked.held", "inbox.blocked.refused", "arrival.data.hint", "arrival.data.not.worte", "arrival.data.not.asin", "arrival.data.choose"}
	for lang, words := range map[string][]string{"de": {"oben", "unten", "unter der Zeile"}, "en": {"above", "below"}} {
		for _, key := range keys {
			text := i18n.T(i18n.Lang(lang), key)
			for _, word := range words {
				if strings.Contains(text, word) {
					t.Errorf("%s %s says %q", lang, key, word)
				}
			}
		}
	}
}

// What a click on "Einlagern" does to the library stands right at the button.
func TestInboxWarnsAtButton(t *testing.T) {
	steps := []change.StepView{{Kind: model.StepCopy, From: "a", To: "b"}}
	for want, r := range map[string]inbox.Result{
		"Einlagern legt das Album ein zweites Mal an.": ready("preview/twice", func(r *inbox.Result) { r.There, r.Plan = &inbox.There{Folder: "Bo/x", Kind: inbox.ThereRelease}, steps }),
		"Bo/x kommt in den Papierkorb":                 ready("preview/new", func(r *inbox.Result) { r.There, r.Replaces, r.Plan = &inbox.There{Folder: "Bo/x"}, "Bo/x", steps }),
	} {
		var page strings.Builder
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Results: []inbox.Result{r}}}); err != nil {
			t.Fatal(err)
		}
		before, _, found := strings.Cut(page.String(), `<form class="btn-row" method="post" action="/eingang/einlagern">`)
		last := before[max(strings.LastIndex(before, "<p "), 0):]
		if !found || !strings.Contains(last, want) || strings.Contains(last, "</details>") {
			t.Errorf("%s: not at the button: %q", r.Folder, last)
		}
	}
}

// A tab with nothing says so and what to do; audiobooks have a tab only where
// there is a library for them.
func TestInboxEmptyTab(t *testing.T) {
	music := []inbox.Result{ready("preview/a", nil)}
	for _, c := range []struct {
		data       inboxView
		has, lacks string
	}{
		{inboxView{Results: music, Libraries: []string{"Novels"}, Art: artBooks}, "Kein Hörbuch wartet.", "Keine Musik wartet."},
		{inboxView{Libraries: []string{"Novels"}, Books: []books.Arrival{{}}, Art: artMusic}, "Keine Musik wartet.", "Kein Hörbuch wartet."},
		{inboxView{Results: music}, "preview/a", "?art=hoerbuecher"},
	} {
		var page strings.Builder
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: c.data}); err != nil {
			t.Fatal(err)
		}
		if got := page.String(); !strings.Contains(got, c.has) || strings.Contains(got, c.lacks) {
			t.Errorf("want %q and not %q:\n%s", c.has, c.lacks, got)
		}
	}
}

// What lies in the inbox though it is stored is no fault.
func TestInboxStoredLabel(t *testing.T) {
	row := inboxRow{Music: &inbox.Result{Found: model.Found{Folder: "auto/x"}, Import: model.StateApplied}}
	if got := row.Label(); got != (rowLabel{"inbox.import.applied", "applied"}) {
		t.Errorf("label %v", got)
	}
}
