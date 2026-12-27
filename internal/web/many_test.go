package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// manyWorld is three albums that may be changed, all picked.
type manyWorld struct {
	server *httptest.Server
	albums *repos.Albums
	lib    *library.Service
	dir    string // of the library
	moves  *repos.Changes
}

func manyAlbums(t *testing.T, discs ...string) manyWorld {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	dir := folders[model.RootLibrary]
	album := func(folder, title, genre, label string) {
		testkit.Audio(t, filepath.Join(dir, folder, "1.flac"), model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"},
			"GENRE": {genre}, "LABEL": {label}, "DATE": {"2001"}})
	}
	album("Ann/[2001] Fog", "Fog", "Pop", "L")
	album("Ann/[2001] Rain", "Rain", "Rock", "L")
	album("Ann/[2001] Snow", "Snow", "Jazz", "L")
	for _, folder := range discs {
		title := "Big" // of a disc beside another: "Big (Disc 1)"
		if _, disc, ok := strings.Cut(folder, " (Disc "); ok {
			title += " (Disc " + disc
		}
		album(folder, title, "Pop", "L")
	}

	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	lib.UseRuns(repos.NewChanges(d), runs)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runs.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	watching(t, in)
	until(t, queues[in].Serving)
	until(t, runs.Serving)

	postLocation(t, server, "/auswahl", url.Values{"alle": {"dazu"}})
	return manyWorld{server: server, albums: repos.NewAlbums(d), lib: lib, dir: dir, moves: repos.NewChanges(d)}
}

func (w manyWorld) tag(t *testing.T, folder, name string) string {
	t.Helper()
	tags, err := taglib.ReadTags(filepath.Join(w.dir, folder, "1.flac"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(tags[name], "; ")
}

// stage waits for the run to be that far and returns its page.
func (w manyWorld) stage(t *testing.T, want library.Stage) string {
	t.Helper()
	for deadline := time.Now().Add(pageWait); w.lib.Many().Stage != want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("stage %q, want %q: %+v", w.lib.Many().Stage, want, w.lib.Many())
		}
	}
	_, body := get(t, w.server, "/durchgang", "de")
	return body
}

// send sends the form of the many albums with these fields changed.
func (w manyWorld) send(t *testing.T, change url.Values) string {
	t.Helper()
	code, body := get(t, w.server, "/auswahl/tags", "de")
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	form := editForm(body)
	for name, values := range change {
		form[name] = values
	}
	_, at := postLocation(t, w.server, "/auswahl/tags", form)
	return at
}

var previewID = regexp.MustCompile(`name="change" value="(\d+)"`)

func (w manyWorld) write(t *testing.T, preview string) string {
	t.Helper()
	id := previewID.FindStringSubmatch(preview)
	if id == nil {
		t.Fatal("no preview:", preview)
	}
	postLocation(t, w.server, "/durchgang/schreiben", url.Values{"change": {id[1]}})
	return w.stage(t, library.StageDone)
}

// Fields for all picked albums (T-01): what differs is left alone without
// input, one preview, a change per album, all taken back at once.
func TestManyAlbums(t *testing.T) {
	w := manyAlbums(t)
	_, form := get(t, w.server, "/auswahl/tags", "de")
	inOrder(t, form, "3 Alben ausgewählt", `name="a.GENRE" value=""`, `placeholder="verschieden"`, `name="war.LABEL" value="L"`)

	if at := w.send(t, nil); at != "/auswahl/tags?gleich" {
		t.Errorf("an untouched form leads to %s", at)
	}
	if at := w.send(t, url.Values{"a.LABEL": {"New"}, "a.DATE": {""}}); at != "/durchgang" {
		t.Fatal(at)
	}
	preview := w.stage(t, library.StagePlanned)
	inOrder(t, preview, "3 Alben werden geändert", "LABEL", "New", "In die Dateien schreiben", "Je Album", "Fog", "Rain")
	if strings.Contains(preview, "GENRE") {
		t.Error("a field that differs was touched:", preview)
	}
	if w.tag(t, "Ann/[2001] Fog", "LABEL") != "L" {
		t.Error("the preview wrote")
	}

	// Changed since the preview: left out, and said so.
	testkit.Audio(t, filepath.Join(w.dir, "Ann/[2001] Rain", "1.flac"), model.Tags{"ALBUM": {"Rain"}, "LABEL": {"Mine"}})
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	done := w.write(t, preview)
	inOrder(t, done, "Geschrieben: 2 von 3 Alben", "Ann/[2001] Rain", "seit der Vorschau geändert", "Alle dieses Durchgangs zurücknehmen (2)")
	got := []string{w.tag(t, "Ann/[2001] Fog", "LABEL"), w.tag(t, "Ann/[2001] Rain", "LABEL"), w.tag(t, "Ann/[2001] Snow", "LABEL"), w.tag(t, "Ann/[2001] Fog", "DATE")}
	if !slices.Equal(got, []string{"New", "Mine", "New", ""}) {
		t.Errorf("written: %q", got)
	}

	_, past := get(t, w.server, "/verlauf", "de")
	inOrder(t, past, "Tags von 2 Alben geändert", `action="/durchgang/zurueck"`)
	run := url.Values{"durchgang": {"1"}}
	if code, ask := send(t, w.server.URL, tokens[w.server], "/durchgang/zurueck", "", run); code != http.StatusOK || !strings.Contains(ask, "Ja, alle zurücknehmen") {
		t.Fatal(code, ask)
	}
	if w.tag(t, "Ann/[2001] Fog", "LABEL") != "New" {
		t.Error("asking took back")
	}
	run.Set("confirm", "1")
	postLocation(t, w.server, "/durchgang/zurueck", run)
	until(t, func() bool { return w.lib.Many().Stage == library.StageDone && w.lib.Many().Purpose == library.ForBack })
	_, back := get(t, w.server, "/durchgang", "de")
	inOrder(t, back, "Zurückgenommen: 2 von 2 Alben")
	got = []string{w.tag(t, "Ann/[2001] Fog", "LABEL"), w.tag(t, "Ann/[2001] Snow", "LABEL"), w.tag(t, "Ann/[2001] Fog", "DATE")}
	if !slices.Equal(got, []string{"L", "L", "2001"}) {
		t.Errorf("taken back: %q", got)
	}
}

// A field emptied for all, one set where it differed, and the warning that the
// rules would want another folder.
func TestManyClearAndFolder(t *testing.T) {
	w := manyAlbums(t)
	w.send(t, url.Values{"leeren": {"GENRE"}, "neu.name": {"album"}, "neu.wert": {"Same"}})
	preview := w.stage(t, library.StagePlanned)
	inOrder(t, preview, "3 Alben gehörten dann in einen anderen Ordner", "Same")
	// Changed on disk only, as the catalogue does not know yet.
	testkit.Audio(t, filepath.Join(w.dir, "Ann/[2001] Rain", "1.flac"), model.Tags{"ALBUM": {"Rain"}, "GENRE": {"Mine"}})
	inOrder(t, w.write(t, preview), "Geschrieben: 2 von 3 Alben", "Ann/[2001] Rain", "seit der Vorschau geändert")
	got := []string{w.tag(t, "Ann/[2001] Fog", "GENRE"), w.tag(t, "Ann/[2001] Fog", "ALBUM"), w.tag(t, "Ann/[2001] Snow", "ALBUM"), w.tag(t, "Ann/[2001] Rain", "GENRE")}
	if !slices.Equal(got, []string{"", "Same", "Same", "Mine"}) {
		t.Errorf("written: %q", got)
	}
}

// While nothing may be written, the form says so and nothing is queued.
func TestManyReadOnly(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "A/B", Title: "B"}}}); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	server := serve(t, d, lib)
	lib.UseRuns(repos.NewChanges(d), jobs.New()) // never served
	postLocation(t, server, "/auswahl", url.Values{"album": {"A/B"}, "wie": {"dazu"}})

	if _, body := get(t, server, "/auswahl/tags", "de"); !strings.Contains(body, "Ändern ist gerade nicht möglich") || strings.Contains(body, "<form class=\"stack\"") {
		t.Error("a form while read-only:", body)
	}
	for path, form := range map[string]url.Values{
		"/auswahl/tags":        {"a.LABEL": {"x"}, "war.LABEL": {""}},
		"/durchgang/schreiben": {"change": {"1"}},
		"/durchgang/zurueck":   {"durchgang": {"1"}, "confirm": {"1"}},
	} {
		if code, _ := postLocation(t, server, path, form); code != http.StatusConflict {
			t.Errorf("%s: %d, want 409", path, code)
		}
	}
	if now := lib.Many(); now.Stage != library.StageNone {
		t.Errorf("something was queued: %+v", now)
	}
}

// An album on two discs counts as one, in what a run says after it (T-01).
func TestManyAlbumsDiscs(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] Big/CD1", "Ann/[2001] Big/CD2")
	// Fog and both discs have the genre already.
	inOrder(t, w.stageAfter(t, url.Values{"a.GENRE": {"Pop"}}), "2 Alben werden geändert.", "2 bleiben, wie sie sind.")

	preview := w.stageAfter(t, url.Values{"a.ALBUMARTIST": {"Bo"}})
	inOrder(t, preview, "4 Alben werden geändert.", "4 Alben gehörten dann in einen anderen Ordner")
	if !strings.Contains(preview, `data-label="Alben">4</td>`) || strings.Contains(preview, `data-label="Alben">5</td>`) {
		t.Error("the column counts folders:", preview)
	}
	done := w.write(t, preview)
	inOrder(t, done, "Geschrieben: 4 von 4 Alben", "4 Alben gehören jetzt in einen anderen Ordner", "Alle dieses Durchgangs zurücknehmen (4)")

	run := strconv.FormatInt(w.lib.Many().Run, 10)
	_, ask := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}})
	inOrder(t, ask, "Alben, die noch zurückzunehmen sind: 4")
	if names := strings.Count(ask, `href="/verlauf/`); names != 4 {
		t.Error("names in the question:", names)
	}

	// A library that is away breaks the taking back off: all albums stand.
	mark, away := filepath.Join(w.dir, ".kontor-library"), filepath.Join(w.dir, "away")
	if err := os.Rename(mark, away); err != nil {
		t.Fatal(err)
	}
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}})
	broken := w.stage(t, library.StageDone)
	inOrder(t, broken, "4 Alben dieses Durchgangs sind nicht zurückgenommen")
	if err := os.Rename(away, mark); err != nil {
		t.Fatal(err)
	}
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}})
	inOrder(t, w.stage(t, library.StageDone), "Zurückgenommen: 4 von 4 Alben")
}

// stageAfter sends the form and returns the page of the preview.
func (w manyWorld) stageAfter(t *testing.T, change url.Values) string {
	t.Helper()
	w.send(t, change)
	return w.stage(t, library.StagePlanned)
}

// Discs that lie beside each other are one album in every number of a page,
// while a move still gets each of their folders. A move goes folder by folder,
// and its page counts them so.
func TestManyDiscsBeside(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] Big (Disc 1)", "Ann/[2001] Big (Disc 2)")
	preview := w.stageAfter(t, url.Values{"a.ALBUMARTIST": {"Bo"}})
	inOrder(t, preview, "4 Alben werden geändert.", "4 Alben gehörten dann in einen anderen Ordner")
	inOrder(t, w.write(t, preview), "Geschrieben: 4 von 4 Alben", "4 Alben gehören jetzt in einen anderen Ordner",
		`value="Ann/[2001] Big (Disc 1)"`, `value="Ann/[2001] Big (Disc 2)"`, "zurücknehmen (4)")

	postLocation(t, w.server, "/umzug", url.Values{"album": w.lib.Many().Movable})
	moved := w.write(t, w.stage(t, library.StagePlanned))
	inOrder(t, moved, "Umgezogen: 5 von 5 Alben", "zurücknehmen (5)")
	run := strconv.FormatInt(w.lib.Many().Run, 10)
	_, ask := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}})
	inOrder(t, ask, "Alben, die noch zurückzunehmen sind: 5")
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}})
	inOrder(t, w.stage(t, library.StageDone), "Zurückgenommen: 5 von 5 Alben")
}
