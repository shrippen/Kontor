package web_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// sites are the servers of heldChanges by their inbox.
var sites = map[*inbox.Service]*httptest.Server{}

// heldChanges serves change 1 of the music with a queue that waits until
// release is called.
func heldChanges(t *testing.T, d *sql.DB) (in *inbox.Service, release func()) {
	t.Helper()
	changed(t, d)
	folders := testkit.Folders(t)
	site, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)
	gate := make(chan struct{})
	if err := queues[in].Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-gate; return nil }}); err != nil {
		t.Fatal(err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			close(gate)
		}
	}
	t.Cleanup(release)
	sites[in] = site
	return in, release
}

// A change that waits is waited for, on its page and in the list.
func TestHistoryAwaits(t *testing.T) {
	d := testkit.Database(t)
	in, _ := heldChanges(t, d)
	server := sites[in]
	for _, path := range []string{"/verlauf", "/verlauf/1"} {
		if _, body := get(t, server, path, "de"); strings.Contains(body, "data-await") {
			t.Errorf("%s waits for nothing:\n%s", path, body)
		}
	}
	if got := post(t, server, "/verlauf/1/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin"); got != 303 {
		t.Fatalf("undo: %d", got)
	}
	for _, path := range []string{"/verlauf", "/verlauf/1"} {
		if _, body := get(t, server, path, "de"); !strings.Contains(body, `data-await="1"`) || !strings.Contains(body, "/static/await.js") {
			t.Errorf("%s does not wait:\n%s", path, body)
		}
	}
}

// What was taken back is told like the rest, with its cover.
func TestHistoryUndoneRow(t *testing.T) {
	d := testkit.Database(t)
	undoneImport := model.Change{Kind: model.ChangeImport, State: model.StateUndone, Title: "Fog", Folder: "Ann/Fog", Created: time.Now(), Ended: time.Now(),
		Steps: []model.Step{{From: model.Place{Root: model.RootInbox, Rel: "auto/x/1.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/1.flac"}}}}
	if _, err := repos.NewChanges(d).Add(undoneImport); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewMatches(d).SetCover(model.Found{Folder: "auto/x"}, model.Cover{Color: "#a0b1c2", Thumb: []byte("x")}, repos.CoverRead); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	_, body := get(t, server, "/verlauf", "de")
	for _, want := range []string{">Fog eingelagert</a>", "zurückgenommen", `src="/eingang/cover?folder=auto%2Fx`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
}

// Undoing tags says so; the ways through the trash are folded.
func TestUndoTagsSaid(t *testing.T) {
	server, in, _ := editServer(t)
	watching(t, in)
	until(t, queues[in].Serving)
	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("t.1.TITLE", "Second")
	postLocation(t, server, editPath, form)
	body = editShows(t, server, "In die Dateien schreiben")
	postLocation(t, server, "/tags-schreiben/Ann%20B/Fog%20%231", editForm(body))
	editShows(t, server, `value="Second"`)

	// folded says whether the ways only show once unfolded.
	folded := func(page string) bool {
		at := strings.Index(page, `class="way"`)
		return at < 0 || strings.LastIndex(page[:at], "<details") > strings.LastIndex(page[:at], "</details>")
	}
	_, question := send(t, server.URL, tokens[server], "/verlauf/1/zuruecknehmen", server.URL, url.Values{})
	if !strings.Contains(question, "Tags werden zurückgesetzt: Fog, ") || !folded(question) {
		t.Errorf("question:\n%s", question)
	}

	post(t, server, "/verlauf/1/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin")
	until(t, func() bool {
		_, body = get(t, server, "/verlauf/1", "de")
		return strings.Contains(body, "Zurückgenommen:")
	})
	for _, path := range []string{"/verlauf/1", "/verlauf/2"} {
		if _, page := get(t, server, path, "de"); !strings.Contains(page, "Tags wurden zurückgesetzt: Fog, ") || !folded(page) {
			t.Errorf("%s:\n%s", path, page)
		}
	}
}

// The one picture found is chosen already; after writing the page says so and
// shows it.
func TestOneCover(t *testing.T) {
	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann", "Fog", "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
	})
	write()
	const base = "/albumcover/Ann/Fog"
	upload(t, server, "/albumcover-hochladen/Ann/Fog", square(t, 3))
	body := settled(t, server, base)
	sums := offered(t, body, "cover", "Hochgeladen")
	if len(sums) != 1 {
		t.Fatalf("offers: %v\n%s", sums, body)
	}
	if !strings.Contains(body, `name="cover" value="`+sums[0]+`" checked>`) {
		t.Errorf("not chosen:\n%s", body)
	}

	sent(t, server, "/albumcover-waehlen/Ann/Fog", url.Values{"cover": {sums[0]}})
	id := changeInput.FindStringSubmatch(settled(t, server, base))
	at := sent(t, server, "/albumcover-schreiben/Ann/Fog", url.Values{"change": {id[1]}})
	body = settled(t, server, at)
	for _, want := range []string{"Gespeichert", `src="/cover/Ann/Fog?`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
	if _, later := get(t, server, base, "de"); strings.Contains(later, "Gespeichert") {
		t.Errorf("still said on a later visit:\n%s", later)
	}
}

// A write that fails is not told as saved because an earlier one stands.
func TestCoverNotSaved(t *testing.T) {
	var library string
	server, _, write := pictureSite(t, &services{}, func(folders files.Folders) {
		library = folders[model.RootLibrary]
		fogTrack(t, filepath.Join(library, "Ann", "Fog", "1.flac"), model.Tags{"TITLE": {"One"}}, nil)
	})
	write()
	const base = "/albumcover/Ann/Fog"
	chosen := func(size byte) string {
		upload(t, server, "/albumcover-hochladen/Ann/Fog", square(t, size))
		sums := offered(t, settled(t, server, base), "cover", "Hochgeladen")
		sent(t, server, "/albumcover-waehlen/Ann/Fog", url.Values{"cover": {sums[len(sums)-1]}})
		id := changeInput.FindStringSubmatch(settled(t, server, base))
		return id[1]
	}
	sent(t, server, "/albumcover-schreiben/Ann/Fog", url.Values{"change": {chosen(3)}})
	settled(t, server, base)

	second := chosen(5)
	covers, _ := filepath.Glob(filepath.Join(library, "Ann", "Fog", "cover.*"))
	if len(covers) != 1 {
		t.Fatalf("covers: %v", covers)
	}
	if err := os.WriteFile(covers[0], []byte("changed by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := sent(t, server, "/albumcover-schreiben/Ann/Fog", url.Values{"change": {second}})
	body := settled(t, server, at)
	if !strings.Contains(body, "Hat nicht geklappt") || strings.Contains(body, "Gespeichert") {
		t.Errorf("%s:\n%s", at, body)
	}
}

// The button that takes the answer is above the long list too.
func TestArrivalTakeAbove(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	form := fogForm()
	a.send(t, "suchen", form)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	body := a.page(t, arrivalAt("", fogArrival))
	take := `value="B000000002">Auswahl in die Felder übernehmen`
	if got := strings.Count(body, take); got != 2 || strings.Index(body, take) > strings.Index(body, "<fieldset") {
		t.Errorf("%d buttons:\n%s", got, body)
	}
}
