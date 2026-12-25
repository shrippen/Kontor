package web_test

import (
	"database/sql"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// happened is what a page may say only of a change that is done.
var happened = []string{"Geändert</h2>", "Ergänzt</h2>", "Angabe geändert", "Angaben geändert", "Angabe ergänzt", "Angaben ergänzt",
	"Neu geschrieben", "Ergänzt wurde", "Ergänzt das Album", "Ersetzt hat das", "liegen im Papierkorb", "kam dafür"}

// planTold is the plan right after the words that announce it, in the open: from
// where to where files go, or the change in words, as a paragraph without a
// class: Kante's .plan, for one, is a preview of fixed height that cuts it off.
var planTold = regexp.MustCompile(`vorgesehen:</p>\s*(<div class="way"><p>|<p>)[^<]*\S`)

// deeds adds to kinds those with a page of their own: what replaces an album,
// and a text with its old version.
func deeds() map[string]model.Change {
	out := map[string]model.Change{}
	for name, kind := range kinds() {
		out[name] = kind.change
	}
	replaces := imported()
	replaces.Replaces = "Ann/Old"
	replaces.Steps = append([]model.Step{{Kind: model.StepMove, From: at(model.RootLibrary, "Ann/Old/1.flac"), To: at(model.RootTrash, "x/1.flac")}}, replaces.Steps...)
	out["replaces"] = replaces
	text := out["text"]
	text.Steps = []model.Step{{Kind: model.StepMove, From: at(model.RootLibrary, "Bob/Sea/desc.txt"), To: at(model.RootTrash, "x/desc.txt")},
		{Kind: model.StepWrite, From: at(model.RootLibrary, "Bob/Sea/desc.txt"), To: at(model.RootLibrary, "Bob/Sea/desc.txt"), Content: "x"}}
	out["text"] = text
	return out
}

// tensePage is the page of a change, and how it announces the plan; "" if done.
type tensePage struct {
	name, plan string
	id         int64
	undo       bool
}

// tensePages stores every kind of change in every state, and the undo of each.
func tensePages(t *testing.T, d *sql.DB) (pages []tensePage) {
	t.Helper()
	plans := map[model.ChangeState]string{model.StateApplied: "", model.StatePlanned: "Das ist vorgesehen", model.StateRunning: "Das ist vorgesehen", model.StateReverting: "Das war vorgesehen",
		model.StateUndone: "Das war vorgesehen", model.StateFailed: "Das war vorgesehen", model.StateStuck: "Das war vorgesehen"}
	for name, c := range deeds() {
		for state, planned := range plans {
			c.State = state
			id := logged(t, d, c)
			pages = append(pages, tensePage{name + " " + string(state), planned, id, false})
			undo := plan.Reverse(c)
			undo.Library, undo.Undoes, undo.State = c.Library, id, state
			pages = append(pages, tensePage{"undo of " + name + " " + string(state), planned, logged(t, d, undo), true})
		}
	}
	return pages
}

// Each page tells what a change did only when it is done: every kind in every
// state, and the undo of each. All others say that it is or was a plan.
func TestPageTense(t *testing.T) {
	d := testkit.Database(t)
	pages := tensePages(t, d)
	server := historyOn(t, d)

	for _, p := range pages {
		code, body := get(t, server, fmt.Sprint("/verlauf/", p.id), "de")
		_, body, _ = strings.Cut(body, "<div class=\"change-sum\"")
		if code != http.StatusOK || strings.Contains(body, "vorgesehen") != (p.plan != "") || !strings.Contains(body, p.plan) {
			t.Errorf("%s: %d, want %q", p.name, code, p.plan)
		}
		if p.plan != "" && !planTold.MatchString(body) {
			t.Errorf("%s: nothing follows %q", p.name, p.plan)
		}
		if p.plan == "" && !p.undo {
			continue
		}
		for _, claim := range happened {
			if strings.Contains(body, claim) {
				t.Errorf("%s: says %q", p.name, claim)
			}
		}
	}
}

// Some of these pages word by word.
func TestPageWords(t *testing.T) {
	d := testkit.Database(t)
	pages := tensePages(t, d)
	server := historyOn(t, d)
	for name, want := range map[string]string{"replaces applied": "„Ann/Old“ kam dafür in den Papierkorb.", "tags applied": "Die alte Fassung kam in den Papierkorb.", "tracks applied": "Ergänzt wurde das Album in Ann/Fog",
		"replaces failed": "Dafür in den Papierkorb: „Ann/Old“", "tags planned": "Angabe zu ändern", "text undone": "Text von Sea neu speichern (1 Datei)", "text stuck": "Text von Sea neu speichern (1 Datei)", "words failed": "Liedtexte von Fog – Ann ändern (1 Datei)"} {
		for _, p := range pages {
			if p.name != name {
				continue
			}
			if _, body := get(t, server, fmt.Sprint("/verlauf/", p.id), "de"); !strings.Contains(html.UnescapeString(body), want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}

// halted stores a change that got stuck after done of its steps were logged.
func halted(t *testing.T, d *sql.DB, c model.Change, done int) int64 {
	t.Helper()
	c.State = model.StateStuck
	id := logged(t, d, c)
	for seq := range done {
		if err := repos.NewChanges(d).Of(c.Library).MarkDone(id, seq, "sum"); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// The question about a stuck change promises no more than can happen: only the
// logged steps and the one it stopped at can go back, and of them some may be
// back already.
func TestAskStuck(t *testing.T) {
	d := testkit.Database(t)
	shelve := model.Change{Kind: model.ChangeShelve, Title: "bootleg/Live", Folder: "bootleg/Live"}
	for i := range 9 {
		name := fmt.Sprintf("Live/%d.flac", i)
		shelve.Steps = append(shelve.Steps, model.Step{Kind: model.StepMove, From: at(model.RootInbox, "bootleg/"+name), To: at(model.RootTrash, "1/"+name)})
	}
	moved, stored := halted(t, d, shelve, 3), halted(t, d, imported(), 0)
	all := halted(t, d, shelve, len(shelve.Steps))
	server := historyOn(t, d)

	ask := func(id int64) (string, string) {
		_, body := postBody(t, server, fmt.Sprint("/verlauf/", id, "/erneut"), nil)
		return open(body), body
	}
	shown, body := ask(moved)
	for _, want := range []string{"höchstens 4 Dateien", "Ein Teil kann schon zurück sein", "Was die Änderung vorhatte"} {
		if !strings.Contains(shown, want) {
			t.Errorf("no %q in\n%s", want, shown)
		}
	}
	back, planned, _ := strings.Cut(body, "Was die Änderung vorhatte")
	if strings.Contains(back, "8.flac") || !strings.Contains(planned, "8.flac") {
		t.Error("a step that never ran is among those that go back, or not told at all")
	}
	if shown, _ = ask(all); !strings.Contains(shown, "höchstens 9 Dateien") {
		t.Error("the most of a change that ran whole")
	}

	// Only the first track may have been stored: nothing of the second returns.
	shown, _ = ask(stored)
	if !strings.Contains(shown, "Folk") || strings.Contains(shown, "Rock") || !strings.Contains(shown, "höchstens 1 Datei") {
		t.Errorf("an import:\n%s", shown)
	}
	if shown, _ = ask(stored); strings.Contains(shown, "bekommen ihren alten Wert zurück<") {
		t.Error("it promises that values return")
	}
}

// The cover and the author are those of the book a change is about. Where a
// move does not stand, that is the old folder; another book in the new one is
// not it.
func TestOwnFace(t *testing.T) {
	const library = "Novels & Plays"
	server, _, _, _ := fixing(t, map[string]string{"Ann/Z": ""})
	d := databases[server]
	books := repos.NewBooks(d, library)
	put := func(folder, title, author string) {
		t.Helper()
		if err := books.Put(model.BookEntry{Folder: folder, Book: model.Book{Title: title, Authors: []string{author}}}); err != nil {
			t.Fatal(err)
		}
	}
	put("Ann/A", "Other", "Ann")
	put("Bob/x", "Sea", "Bob")
	put("Cid/new", "Fog", "Cid")
	titles := map[int64]string{}
	move := func(title, from, to string, state model.ChangeState) int64 {
		id := logged(t, d, model.Change{Kind: model.ChangeMove, Library: library, Title: title, Folder: to, Replaces: from, State: state,
			Steps: []model.Step{{Kind: model.StepMove, From: at(model.RootLibrary, from+"/1.m4b"), To: at(model.RootLibrary, to+"/1.m4b")}}})
		titles[id] = title
		return id
	}
	want := map[int64]string{
		move("Sea", "Bob/x", "Ann/A", model.StateFailed):      "Bob",
		move("Sea", "Bob/x", "Ann/A", model.StateUndone):      "Bob",
		move("Sea", "Bob/x", "Ann/A", model.StateStuck):       "",
		move("Sea", "Bob/x", "Ann/A", model.StateApplied):     "", // moved on since, and another came
		move("Fog", "Cid/old", "Cid/new", model.StateApplied): "Cid",
	}
	lost := logged(t, d, model.Change{Kind: model.ChangeImport, Library: library, Title: "Lost", Folder: "Ann/A", State: model.StateUndone})
	want[lost], titles[lost] = "", "Lost"

	_, list := get(t, server, "/verlauf", "de")
	for id, author := range want {
		_, line, _ := strings.Cut(list, fmt.Sprintf(`<a href="/verlauf/%d">`, id))
		line, _, _ = strings.Cut(line, "</small>")
		// None of these books has a cover: its title stands in for it.
		if before, _, _ := strings.Cut(list, fmt.Sprintf(`<a href="/verlauf/%d">`, id)); !strings.Contains(before[strings.LastIndex(before, "<li>"):], `<span class="cover-title" aria-hidden="true">`+titles[id]+"</span>") {
			t.Errorf("change %d: no title %q in place of a cover", id, titles[id])
		}
		_, page := get(t, server, fmt.Sprint("/verlauf/", id), "de")
		page, _, _ = strings.Cut(page, `<div class="change-sum"`)
		_, page, _ = strings.Cut(page, "<main")
		for _, other := range []string{"Ann", "Bob", "Cid"} {
			if strings.Contains(line, "· "+other) != (other == author) || strings.Contains(page, "· "+other) != (other == author) {
				t.Errorf("change %d is by %q, but it says %s\n%s", id, author, line, page)
			}
		}
	}
}

// The commands and messages speak of a change by its number.
func TestChangeNumber(t *testing.T) {
	d := testkit.Database(t)
	c := imported()
	c.State = model.StateApplied
	id := logged(t, d, c)
	server := historyOn(t, d)
	if _, body := get(t, server, fmt.Sprint("/verlauf/", id), "de"); !strings.Contains(body, fmt.Sprintf("Änderung %d</small>", id)) {
		t.Error("no number")
	}
}

// One of a thing is not told as many.
func TestOneOf(t *testing.T) {
	d := testkit.Database(t)
	text := deeds()["text"]
	text.State = model.StateApplied
	id := logged(t, d, text)
	track := imported()
	track.State, track.Steps = model.StateApplied, track.Steps[:1]
	one := logged(t, d, track)
	stuck := model.Change{Library: "Novels", Kind: model.ChangeMove, Run: 3, Title: "Sea", Folder: "a", Replaces: "b"}
	for _, state := range []model.ChangeState{model.StateStuck, model.StateRunning, model.StateApplied} {
		stuck.State = state
		logged(t, d, stuck)
	}
	server := historyOn(t, d)
	for lang, wants := range map[string][]string{"de": {"Die alte Fassung kam in den Papierkorb.", ">1 hängt<", ">1 läuft<", "<b>1</b><span>Titel<"}, "en": {"The old version went to the trash.", ">1 stuck<", ">1 running<", "<b>1</b><span>Track<"}} {
		body := ""
		for _, path := range []string{fmt.Sprint("/verlauf/", id), fmt.Sprint("/verlauf/", one), "/verlauf"} {
			_, page := get(t, server, path, lang)
			body += page
		}
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q", lang, want)
			}
		}
		for _, wrong := range []string{"1 Dateien", "1 files"} {
			if strings.Contains(body, wrong) {
				t.Errorf("%s: %q", lang, wrong)
			}
		}
	}

	names := map[string]string{}
	for i := range 6 {
		names[fmt.Sprintf("Ann/B%d", i)] = "\xfc"
	}
	fixes, _, begin, _ := fixing(t, names)
	begin()
	form := picked(says(t, fixes, fixPage+"?art=book.desc"))
	form.Del("confirm")
	if _, body := postBody(t, fixes, fixPage+"/texte", form); !strings.Contains(body, "und noch 1<") {
		t.Error("the sixth of six")
	}
}

// Where no folder can go there is nothing to agree to: the page says why.
func TestShelveNone(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	form := url.Values{"pick": {pickOf("0", "bootleg/Nope")}, "lane": {"preview"}}
	for path, title := range map[string]string{manyMove: "Nichts zu verschieben", manyTrash: "Nichts für den Papierkorb"} {
		_, body := postBody(t, server, path, form)
		if pageTitle(body) != title || !strings.Contains(open(body), ">unbekannt<") || strings.Contains(body, `name="confirm"`) || !strings.Contains(body, `href="/eingang">Zurück`) {
			t.Errorf("%s: %q\n%s", path, pageTitle(body), open(body))
		}
	}
}
