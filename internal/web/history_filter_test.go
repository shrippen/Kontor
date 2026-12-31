package web_test

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// historyOf stores four changes and a run of three moves, and serves them.
func historyOf(t *testing.T, more int) func(path string) string {
	t.Helper()
	d := testkit.Database(t)
	store(t, d, model.Change{Kind: model.ChangeImport, State: model.StateApplied, Title: "Fog – Ann", Folder: "Ann/Fog"})
	store(t, d, model.Change{Kind: model.ChangeEdit, State: model.StateApplied, Title: "Sea – Ann", Folder: "Ann/Sea",
		Steps: []model.Step{stepWrite("Ann/Sea/01.flac")}})
	store(t, d, model.Change{Kind: model.ChangeImport, State: model.StateFailed, Title: "Night – Bob", Folder: "Bob/Night"})
	store(t, d, model.Change{Kind: model.ChangeImport, State: model.StateUndone, Title: "Ärger – Bob", Folder: "Bob/Ärger"})
	for _, name := range []string{"Uno", "Due", "Tre"} {
		store(t, d, model.Change{Kind: model.ChangeMove, State: model.StateApplied, Title: name, Folder: "Cid/" + name, Replaces: "old/" + name, Run: 1})
	}
	for i := range more {
		store(t, d, model.Change{Kind: model.ChangeImport, State: model.StateApplied, Title: "Box", Folder: fmt.Sprintf("Box/%d", i)})
	}
	return historySite(t, d)
}

func store(t *testing.T, d *sql.DB, c model.Change) {
	t.Helper()
	c.Created = time.Now()
	if _, err := repos.NewChanges(d).Add(c); err != nil {
		t.Fatal(err)
	}
}

// The history is searched by name, and narrowed by kind and state; a run of
// which only a part fits says so.
func TestHistoryFilter(t *testing.T) {
	page := historyOf(t, 0)
	fog, sea, night, anger := `href="/verlauf/1"`, `href="/verlauf/2"`, `href="/verlauf/3"`, `href="/verlauf/4"`

	for _, c := range []struct {
		query string
		wants []string
	}{
		{"", []string{fog, sea, night, anger, `data-typing`, `name="art"`, `name="zustand"`, "!Filter zurücksetzen", "!Treffer:"}},
		{"q=ann%2Ffog", []string{fog, "!" + sea, "!" + night, `value="ann/fog"`}},
		{"q=%C3%A4RGER", []string{anger, "!" + fog}},
		{"art=tags", []string{sea, "!" + fog, `<option value="tags" selected>`}},
		{"zustand=failed", []string{night, "!" + fog, "!" + anger}},
		{"zustand=undone", []string{anger, "!" + night}},
		{"art=store&zustand=failed", []string{night, "!" + fog, "!" + sea}},
		{"q=due", []string{"3 Alben", "Treffer: 1 von 3", `>Due</a>`, "!>Uno</a>"}},
		{"q=nothing", []string{"Keine Änderung passt dazu.", "Filter zurücksetzen", `data-typing`}},
		{"art=unheard&zustand=unheard", []string{fog, sea}},
	} {
		body := page("/verlauf?" + c.query)
		for _, want := range c.wants {
			inBody(t, "?"+c.query, body, want)
		}
	}
}

// Turning the page keeps the filters.
func TestHistoryFilterPaged(t *testing.T) {
	page := historyOf(t, 55)
	query := url.Values{"q": {"box"}, "art": {"store"}}
	body := page("/verlauf?" + query.Encode())
	inBody(t, "first", body, `href="/verlauf?art=store&amp;q=box&amp;seite=2"`)
	next := page("/verlauf?art=store&q=box&seite=2")
	inBody(t, "second", next, `href="/verlauf?art=store&amp;q=box&amp;seite=1"`)
	inBody(t, "second", next, `!href="/verlauf/1"`)
}

// inBody is one want of holds, for a page already read: "!" before it, not there.
func inBody(t *testing.T, name, body, want string) {
	t.Helper()
	text, not := strings.CutPrefix(want, "!")
	if strings.Contains(body, text) == not {
		t.Errorf("%s: %q wrong", name, want)
	}
}
