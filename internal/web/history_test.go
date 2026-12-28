package web_test

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	undoButton = `action="/verlauf/1/zuruecknehmen"`
	// speedChanges are the changes of TestSpeed, each of speedSteps files.
	speedChanges = 2000
	speedSteps   = 12
)

// changed stores an applied import, as change 1, that added a track to the
// album Ann/Fog.
func changed(t *testing.T, d *sql.DB) {
	t.Helper()
	step := model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "auto/fog/1.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/01.flac"},
		After: model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}}}
	c := model.Change{Kind: model.ChangeImport, State: model.StateApplied, Title: "fog", Folder: "Ann/Fog", Created: time.Now(), Joins: []string{"02.flac"}, Steps: []model.Step{step}}
	if _, err := repos.NewChanges(d).Add(c); err != nil {
		t.Fatal(err)
	}
}

// The list and the page of a change have the button only while changing is
// on; taking back asks first.
func TestHistoryPages(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Title: "Fog", Artist: "Ann"}}}); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(albums, repos.NewMark(d), folders, rules(t)), folders, nil)

	paths := []string{"/verlauf", "/verlauf/1", "/album/Ann/Fog?reiter=verlauf"}
	for _, path := range paths {
		code, body := get(t, server, path, "de")
		if code != http.StatusOK || !strings.Contains(body, "Fog ergänzt") || strings.Contains(body, "ausgeführt") || !strings.Contains(body, `href="/verlauf"`) {
			t.Errorf("%s: %d\n%s", path, code, body)
		}
		if strings.Contains(body, undoButton) {
			t.Errorf("%s: a button while the read-only switch is on", path)
		}
	}
	if got := post(t, server, "/verlauf/1/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin"); got != http.StatusConflict {
		t.Errorf("undo while read-only: %d, want 409", got)
	}

	watching(t, in)
	until(t, queues[in].Serving)
	for _, path := range paths {
		if _, body := get(t, server, path, "de"); !strings.Contains(body, undoButton) {
			t.Errorf("%s: no button:\n%s", path, body)
		}
	}
	if _, body := get(t, server, "/verlauf/1", "en"); !strings.Contains(body, "Inbox/auto/fog/1.flac → <ins>Ann/Fog/01.flac</ins>") || !strings.Contains(body, "Undo") {
		t.Errorf("steps missing:\n%s", body)
	}
	if _, body := get(t, server, "/verlauf/1", "de"); !strings.Contains(body, "Ergänzt wurde das Album in Ann/Fog") {
		t.Errorf("not said that it joined an album:\n%s", body)
	}
}

// An unknown number is no change, a form from another site is refused.
func TestHistoryRefusals(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)

	for _, path := range []string{"/verlauf/9", "/verlauf/x"} {
		if code, _ := get(t, server, path, "de"); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
	for path, want := range map[string]int{"/verlauf/9/zuruecknehmen": http.StatusNotFound, "/verlauf/9/erneut": http.StatusNotFound, "/verlauf/1/erneut": http.StatusConflict} {
		if got := post(t, server, path, url.Values{}, "same-origin"); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
	for _, path := range []string{"/verlauf/1/zuruecknehmen", "/verlauf/1/erneut"} {
		if got := post(t, server, path, url.Values{"confirm": {"1"}}, "cross-site"); got != http.StatusForbidden {
			t.Errorf("%s from another site: %d, want 403", path, got)
		}
	}
}

// Without confirm the form only asks; with it the undo is queued, and what
// it refuses shows on the page.
func TestHistoryUndo(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/verlauf/1/zuruecknehmen", nil)
	req.Header.Set("Accept-Language", "de")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "Ja, zurücknehmen") || !strings.Contains(string(body), `name="confirm" value="1"`) {
		t.Errorf("confirmation: %d\n%s", res.StatusCode, body)
	}

	// The files of the change are not there: the undo is refused.
	if got := post(t, server, "/verlauf/1/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("undo: %d, want 303", got)
	}
	var page string
	until(t, func() bool {
		_, page = get(t, server, "/verlauf/1", "de")
		return strings.Contains(page, "Hat nicht geklappt: ")
	})
	if !strings.Contains(page, "Fog ergänzt</h1>") {
		t.Errorf("the state changed:\n%s", page)
	}
}

// The list, the page of a change and the question before an undo name a
// library that is not the music.
func TestHistoryNamesLibrary(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d) // change 1, of the music
	book := model.Change{Kind: model.ChangeImport, State: model.StateApplied, Title: "book", Folder: "Ann/Fog", Created: time.Now()}
	if _, err := repos.NewChanges(d).Of("Books & more").Add(book); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	libraries[in]["Books & more"] = libraries[in][model.MusicLibrary] // nothing is taken back here
	watching(t, in)
	until(t, queues[in].Serving)

	for lang, want := range map[string]string{"de": "Bibliothek: Books &amp; more", "en": "Library: Books &amp; more"} {
		for path, times := range map[string]int{"/verlauf": 1, "/verlauf/2": 1, "/verlauf/1": 0} {
			if _, body := get(t, server, path, lang); strings.Count(body, want) != times {
				t.Errorf("%s: %q %d times, want %d", path, want, strings.Count(body, want), times)
			}
		}
	}

	for id, times := range map[string]int{"1": 0, "2": 1} {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/verlauf/"+id+"/zuruecknehmen", nil)
		req.Header.Set("Accept-Language", "de")
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(body), "Ja, zurücknehmen") || strings.Count(string(body), "Bibliothek: Books &amp; more") != times {
			t.Errorf("question about change %s: %d, want the library %d times", id, res.StatusCode, times)
		}
	}
}

// until polls until ok.
func until(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(pageWait); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

// speedHistory fills the history: many imports of one album each, from
// folders that left the inbox.
func speedHistory(t *testing.T, d *sql.DB) {
	t.Helper()
	log := repos.NewChanges(d)
	for i := range speedChanges {
		c := model.Change{Kind: model.ChangeImport, State: model.StateApplied, Folder: fmt.Sprintf("Artist/Album %d", i), Created: time.Now()}
		for n := range speedSteps {
			c.Steps = append(c.Steps, model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: fmt.Sprintf("auto/Done %d/%02d.flac", i, n)}, To: model.Place{Root: model.RootLibrary, Rel: fmt.Sprintf("%s/%02d.flac", c.Folder, n)},
				After: model.Tags{"ALBUM": {"Album"}, "ALBUMARTIST": {"Artist"}}})
		}
		c.Report = speedReport()
		// Then the originals leave the inbox.
		c = plan.Clear(c, fmt.Sprintf("auto/Done %d", i), c.Created)
		if _, err := log.Add(c); err != nil {
			t.Fatal(err)
		}
	}
}

// speedReport is a report of about 10 kB, as a long album has.
func speedReport() *model.ImportReport {
	out := &model.ImportReport{Why: model.ChoiceSure}
	for i := range 100 {
		out.Fields = append(out.Fields, model.FieldOrigin{Name: fmt.Sprintf("FIELD%d", i),
			From: []model.FieldFrom{{Source: model.SrcMusicBrainz, Tracks: []string{"1", "2", "3", "4", "5", "6", "7", "8"}}}})
	}
	return out
}

// A page of a long history answers within the budget, with its buttons.
func TestSpeedHistory(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	speedHistory(t, d)
	// An album of the history: its page looks up how it came in (#291).
	if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Artist/Album 3", Tracks: 1}}}); err != nil {
		t.Fatal(err)
	}

	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in) // served, the history also decides on the buttons
	until(t, queues[in].Serving)
	for _, path := range []string{"/verlauf", "/verlauf?seite=40", "/verlauf/1", "/album/Artist/Album%203"} {
		timed(t, server, path)
	}
}

// A stuck change says what its button does, and asks first: it goes back,
// it does not go on.
func TestHistoryStuck(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	log := repos.NewChanges(d)
	if err := log.SetState(1, model.StateStuck, "in the way"); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)

	if _, body := get(t, server, "/verlauf", "de"); !strings.Contains(body, "Zustand davor herstellen") {
		t.Errorf("the button does not say what it does:\n%s", body)
	}
	if got := post(t, server, "/verlauf/1/erneut", url.Values{}, "same-origin"); got != http.StatusOK {
		t.Errorf("without confirm: %d, want the question", got)
	}
	if c, err := log.Get(1); err != nil || c.State != model.StateStuck {
		t.Errorf("changed without confirm: %v %v", c.State, err)
	}
	if got := post(t, server, "/verlauf/1/erneut", url.Values{"confirm": {"1"}}, "same-origin"); got != http.StatusSeeOther {
		t.Errorf("with confirm: %d, want 303", got)
	}
}

// A move says from which folder to which, its undo the other way round, and
// neither that something was replaced.
func TestHistoryMove(t *testing.T) {
	d := testkit.Database(t)
	moved, err := plan.Move(plan.Relocation{Title: "Fog", From: "Ann/x", To: "Ann/Fog", Held: []plan.Held{{Name: "1.mp3", Sum: "1"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []model.Change{moved, plan.Reverse(moved)} {
		c.State, c.Created = model.StateApplied, time.Now()
		if _, err := repos.NewChanges(d).Of("novels").Add(c); err != nil {
			t.Fatal(err)
		}
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	for path, want := range map[string]string{"/verlauf/1": "Ann/x → Ann/<ins>Fog</ins>", "/verlauf/2": "Ann/Fog → Ann/<ins>x</ins>", "/verlauf": "Fog verschoben"} {
		if _, body := get(t, server, path, "de"); !strings.Contains(body, want) || strings.Contains(body, "Ersetzt") {
			t.Errorf("%s: no %q", path, want)
		}
	}
}
