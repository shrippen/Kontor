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
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// manyWorld is three albums that may be changed, all picked.
type manyWorld struct {
	server *httptest.Server
	albums *repos.Albums
	lib    *library.Service
	care   *albumcare.Service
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
	care := albumCareOf(t, d, lib, folders)
	server, in := serveInbox(t, d, lib, folders, nil)
	runs := jobs.New()
	care.UseRuns(repos.NewChanges(d), runs)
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
	return manyWorld{server: server, albums: repos.NewAlbums(d), lib: lib, care: care, dir: dir, moves: repos.NewChanges(d)}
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
func (w manyWorld) stage(t *testing.T, want albumcare.Stage) string {
	t.Helper()
	for deadline := time.Now().Add(pageWait); w.care.Many().Stage != want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("stage %q, want %q: %+v", w.care.Many().Stage, want, w.care.Many())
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
	return w.stage(t, albumcare.StageDone)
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
	preview := w.stage(t, albumcare.StagePlanned)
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
	until(t, func() bool {
		return w.care.Many().Stage == albumcare.StageDone && w.care.Many().Purpose == albumcare.ForBack
	})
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
	preview := w.stage(t, albumcare.StagePlanned)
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
	care := albumCareOf(t, d, lib, nil)
	server := serve(t, d, lib)
	care.UseRuns(repos.NewChanges(d), jobs.New()) // never served
	postLocation(t, server, "/auswahl", url.Values{"album": {"A/B"}, "wie": {"dazu"}})

	if _, body := get(t, server, "/auswahl/tags", "de"); !strings.Contains(body, "Ändern ist gerade nicht möglich") || strings.Contains(body, "<form class=\"stack\"") {
		t.Error("a form while read-only:", body)
	}
	for path, form := range map[string]url.Values{
		"/auswahl/tags":        {"a.LABEL": {"x"}, "war.LABEL": {""}},
		"/durchgang/schreiben": {"change": {"1"}},
		"/durchgang/rest":      {"change": {"1"}},
		"/durchgang/zurueck":   {"durchgang": {"1"}, "confirm": {"1"}},
	} {
		if code, _ := postLocation(t, server, path, form); code != http.StatusConflict {
			t.Errorf("%s: %d, want 409", path, code)
		}
	}
	if now := care.Many(); now.Stage != albumcare.StageNone {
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

	run := strconv.FormatInt(w.care.Many().Run, 10)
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
	broken := w.stage(t, albumcare.StageDone)
	inOrder(t, broken, "4 Alben dieses Durchgangs sind nicht zurückgenommen")
	if err := os.Rename(away, mark); err != nil {
		t.Fatal(err)
	}
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Zurückgenommen: 4 von 4 Alben")
}

// stageAfter sends the form and returns the page of the preview.
func (w manyWorld) stageAfter(t *testing.T, change url.Values) string {
	t.Helper()
	w.send(t, change)
	return w.stage(t, albumcare.StagePlanned)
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

	postLocation(t, w.server, "/umzug", url.Values{"album": w.care.Many().Movable})
	moved := w.write(t, w.stage(t, albumcare.StagePlanned))
	inOrder(t, moved, "Umgezogen: 5 von 5 Alben", "zurücknehmen (5)")
	run := strconv.FormatInt(w.care.Many().Run, 10)
	_, ask := postBody(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}})
	inOrder(t, ask, "Alben, die noch zurückzunehmen sind: 5")
	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {run}, "confirm": {"1"}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Zurückgenommen: 5 von 5 Alben")
}

// A preview over more albums than a sample offers to try five; after it the
// page tells which, takes them back and writes the others. A second click and
// an old page write nothing.
func TestManySample(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] A", "Ann/[2001] B", "Ann/[2001] C", "Ann/[2001] D")
	w.send(t, url.Values{"neu.name": {"MOOD"}, "neu.wert": {"calm"}})
	preview := w.stage(t, albumcare.StagePlanned)
	inOrder(t, preview, "7 Alben werden geändert", "In die Dateien schreiben", "Erst an 5 Alben")
	id := previewID.FindStringSubmatch(preview)[1]
	sample := url.Values{"change": {id}, "probe": {"1"}}

	postLocation(t, w.server, "/durchgang/schreiben", sample)
	done := w.stage(t, albumcare.StageDone)
	inOrder(t, done, "Geschrieben: 5 von 5 Alben", "Probe. Sieh dir diese Alben an", `href="/album/Ann/`, "Probe zurücknehmen",
		"2 weitere Alben der Vorschau sind noch nicht geändert. Eine neue Vorschau verwirft sie.", "Die übrigen 2 ändern")
	if _, at := postLocation(t, w.server, "/durchgang/schreiben", sample); at != "/durchgang" || w.care.Many().Run != 1 {
		t.Error("a second click:", at, w.care.Many().Run)
	}

	postLocation(t, w.server, "/durchgang/zurueck", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	back := w.stage(t, albumcare.StageDone)
	inOrder(t, back, "Zurückgenommen: 5 von 5 Alben", "Die übrigen 2 ändern")
	if strings.Contains(back, "Probe. Sieh") || w.tag(t, "Ann/[2001] A", "MOOD") != "" {
		t.Error("the sample still shows:", back)
	}

	postLocation(t, w.server, "/durchgang/rest", url.Values{"change": {id}})
	rest := w.stage(t, albumcare.StageDone)
	inOrder(t, rest, "Geschrieben: 2 von 2 Alben", "Alle dieses Durchgangs zurücknehmen (2)")
	if strings.Contains(rest, "/durchgang/rest") || w.tag(t, "Ann/[2001] A", "MOOD") != "" || w.tag(t, "Ann/[2001] Snow", "MOOD") != "calm" {
		t.Error("the rest:", rest)
	}
	if _, at := postLocation(t, w.server, "/durchgang/rest", url.Values{"change": {id}}); at != "/durchgang" || w.care.Many().Run != 2 {
		t.Error("a second click:", at)
	}
}

// An album of the rest that was written since, say its loudness, is left out;
// the page says that it needs a new preview.
func TestManyRestStale(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] A", "Ann/[2001] B", "Ann/[2001] C", "Ann/[2001] D")
	w.send(t, url.Values{"neu.name": {"MOOD"}, "neu.wert": {"calm"}})
	id := previewID.FindStringSubmatch(w.stage(t, albumcare.StagePlanned))[1]
	postLocation(t, w.server, "/durchgang/schreiben", url.Values{"change": {id}, "probe": {"1"}})
	const again = "Für geänderte Alben braucht es eine neue Vorschau."
	if done := w.stage(t, albumcare.StageDone); strings.Contains(done, again) {
		t.Error("nothing was left out:", done)
	}

	testkit.Audio(t, filepath.Join(w.dir, "Ann/[2001] Snow", "1.flac"), model.Tags{"ALBUM": {"Snow"}, "REPLAYGAIN_ALBUM_GAIN": {"1 dB"}})
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	postLocation(t, w.server, "/durchgang/rest", url.Values{"change": {id}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Geschrieben: 1 von 2 Alben", "seit der Vorschau geändert", again)
}

// Five albums are written at once or not at all: no sample is offered, and one
// asked for all the same writes nothing.
func TestManyTooFewToTry(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] A", "Ann/[2001] B")
	w.send(t, url.Values{"neu.name": {"MOOD"}, "neu.wert": {"calm"}})
	preview := w.stage(t, albumcare.StagePlanned)
	if strings.Contains(preview, "Erst an") {
		t.Error(preview)
	}
	postLocation(t, w.server, "/durchgang/schreiben", url.Values{"change": {previewID.FindStringSubmatch(preview)[1]}, "probe": {"1"}})
	if got := w.care.Many().Stage; got != albumcare.StagePlanned {
		t.Error(got)
	}
}

// The loudness page offers a sample as well; it and what it left show on the
// page of the run.
func TestLoudSample(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] A", "Ann/[2001] B", "Ann/[2001] C", "Ann/[2001] D")
	queue := jobs.New()
	w.care.UseMeter(even{}, -18, plan.TagRules{}, queue)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	until(t, queue.Serving)

	post(t, w.server, "/wartung/lautheit", url.Values{"alle": {"1"}}, "same-origin")
	until(t, func() bool { run := w.care.LoudStatus(); return !run.Measuring && run.Count(albumcare.LoudReady) == 7 })
	_, page := get(t, w.server, "/wartung/lautheit", "de")
	inOrder(t, page, `action="/wartung/lautheit/schreiben"`, "Erst an 5 Alben")

	sample := url.Values{"probe": {"1"}}
	if _, at := postLocation(t, w.server, "/wartung/lautheit/schreiben", sample); at != "/durchgang" {
		t.Fatal(at)
	}
	trial := w.stage(t, albumcare.StageDone)
	inOrder(t, trial, "Geschrieben: 5 von 5 Alben", "Probe zurücknehmen", "Die übrigen 2 ändern")
	if _, at := postLocation(t, w.server, "/wartung/lautheit/schreiben", sample); at != "/durchgang" || w.care.Many().Run != 1 {
		t.Error("a second click:", at, w.care.Many().Run)
	}
	if _, page = get(t, w.server, "/wartung/lautheit", "de"); strings.Contains(page, "Erst an") {
		t.Error("a sample beside one that waits:", page)
	}
}

// The pages say why no sample is offered: a move of five alone would leave a
// folder in two spellings, or the rest of another sample waits.
func TestNoSampleSaid(t *testing.T) {
	const spelled = "Keine Probe: Zögen nur 5 Alben um, gäbe es einen Ordner in zwei Schreibweisen."
	w := manyAlbums(t)
	var folders []string
	for _, title := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		folders = append(folders, "bea/"+title)
		testkit.Audio(t, filepath.Join(w.dir, "bea", title, "1.flac"),
			model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Bea"}, "TITLE": {"One"}, "DATE": {"2001"}})
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	preview := w.move(t, url.Values{"album": folders})
	inOrder(t, preview, "7 Alben ziehen um", spelled)

	// Two albums are too few for a sample, which needs no word.
	if two := w.move(t, url.Values{"album": folders[:2]}); strings.Contains(two, "Keine Probe") {
		t.Error("too few:", two)
	}
}

// The loudness page says why, while the rest of a sample of tags waits.
func TestNoLoudSampleSaid(t *testing.T) {
	w := manyAlbums(t, "Ann/[2001] A", "Ann/[2001] B", "Ann/[2001] C", "Ann/[2001] D")
	queue := jobs.New()
	w.care.UseMeter(even{}, -18, plan.TagRules{}, queue)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	until(t, queue.Serving)

	w.send(t, url.Values{"neu.name": {"MOOD"}, "neu.wert": {"calm"}})
	id := previewID.FindStringSubmatch(w.stage(t, albumcare.StagePlanned))[1]
	postLocation(t, w.server, "/durchgang/schreiben", url.Values{"change": {id}, "probe": {"1"}})
	w.stage(t, albumcare.StageDone)
	post(t, w.server, "/wartung/lautheit", url.Values{"alle": {"1"}}, "same-origin")
	until(t, func() bool { run := w.care.LoudStatus(); return !run.Measuring && run.Count(albumcare.LoudReady) == 7 })

	_, page := get(t, w.server, "/wartung/lautheit", "de")
	inOrder(t, page, `action="/wartung/lautheit/schreiben"`,
		"Keine Probe: Es warten noch die übrigen einer früheren Probe.", `href="/durchgang"`)
	if strings.Contains(page, `name="probe"`) {
		t.Error("a sample beside one that waits:", page)
	}
}

// While a sample of a move waits to go on, its rest is neither offered nor
// written: it would take the place of what waits.
func TestMoveSampleRest(t *testing.T) {
	w := manyAlbums(t)
	for _, title := range []string{"A", "B", "C", "D"} {
		testkit.Audio(t, filepath.Join(w.dir, "Ann/[2001] "+title, "1.flac"),
			model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, "DATE": {"2001"}})
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	postLocation(t, w.server, "/auswahl", url.Values{"alle": {"dazu"}})
	preview := w.move(t, url.Values{"wahl": {"1"}})
	id := previewID.FindStringSubmatch(preview)[1]
	postLocation(t, w.server, "/durchgang/schreiben", url.Values{"change": {id}, "probe": {"1"}})
	inOrder(t, w.stage(t, albumcare.StageDone), "Umgezogen: 5 von 5 Alben", "Die übrigen 2 ändern")

	// As a stopped sample leaves it.
	if err := w.moves.SetMoves([]model.Relocating{{Run: 1, Folder: "Ann/[2001] Gone", State: model.MoveWaiting}}); err != nil {
		t.Fatal(err)
	}
	_, page := get(t, w.server, "/durchgang", "de")
	inOrder(t, page, "Ein Umzug ist unterbrochen")
	if strings.Contains(page, "/durchgang/rest") {
		t.Error("the rest is offered:", page)
	}
	postLocation(t, w.server, "/durchgang/rest", url.Values{"change": {id}})
	if got := w.care.Many(); got.Run != 1 || got.Remaining.Albums != 2 {
		t.Errorf("the rest was written: %+v", got)
	}

	postLocation(t, w.server, "/umzug/verwerfen", nil)
	_, page = get(t, w.server, "/durchgang", "de")
	inOrder(t, page, "Die übrigen 2 ändern")
}
