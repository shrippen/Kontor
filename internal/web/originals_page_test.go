package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/originals"
	"kontor/internal/testkit"
)

const (
	originalsPage = "/wartung/originale"
	retirePage    = originalsPage + "/wegraeumen"
	shelfName     = "Novels"
)

// originalsSite is the pages over one library with a backup.
type originalsSite struct {
	server  *httptest.Server
	books   *books.Service
	backup  *originals.Service
	db      *sql.DB
	folders files.Folders
	history *jobs.Queue // takes changes back; not served yet
	fixes   *jobs.Queue // of the originals
	music   files.Folders
}

// waitingDecoder measures nothing until the test ends or the check is stopped.
type waitingDecoder struct{}

func (waitingDecoder) Decode(ctx context.Context, _ string) (time.Duration, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

type writing string

const (
	readWrite writing = "write"
	readOnly  writing = "read-only"
)

// originalsPages starts them; fill puts files there before the library is read.
func originalsPages(t *testing.T, decoder originals.Decoder, mode writing, fill func(files.Folders)) originalsSite {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	folders[model.RootBackup] = t.TempDir()
	changes := change.New(repos.NewChanges(d).Of(shelfName), repos.NewMark(d).Of(shelfName), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{shelfName: changes}).Adopt(shelfName); err != nil {
		t.Fatal(err)
	}
	if fill != nil {
		fill(folders)
	}
	service := books.New([]books.Library{{Name: shelfName, Folders: folders, Books: repos.NewBooks(d, shelfName), Marks: repos.NewMark(d).Of(shelfName), Paths: bookRules(), Changes: changes}})
	backup := originalsOf(t, service)
	backup.UseOriginals(repos.NewOriginals(d), folders)
	pulse := repos.NewPulse(d)
	t.Cleanup(func() { pulse.Close() })
	backup.UseBeat(pulse.Beat)
	checks, fixes := jobs.New(), jobs.New()
	backup.UseDecoder(decoder, checks)
	service.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: jobs.New(), Fixes: fixes, Looks: jobs.New()})
	backup.Resume()
	if _, err := service.Scan(t.Context(), shelfName, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ScanOriginals(t.Context()); err != nil {
		t.Fatal(err)
	}
	keep(t, bookServices, d, service)

	work(t, checks)
	if mode == readWrite {
		work(t, fixes)
	}
	music := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), music, rules(t)), music, nil)
	libraries[in][shelfName] = changes
	keep(t, databases, server, d)
	return originalsSite{server, service, backup, d, folders, queues[in], fixes, music}
}

// stored puts an original and its book into the catalogues, as long as each
// other; extra is how much longer the original is.
func (s originalsSite) stored(t *testing.T, name string, length, extra time.Duration, verdict model.CheckVerdict) {
	t.Helper()
	stamp := time.Unix(1_700_000_000, 0)
	author, asin := "Author "+name, fmt.Sprintf("B0%08d", length/time.Second)
	folder := author + "/" + name
	m4b := model.File{Name: name + ".m4b", Size: 1000, Changed: stamp}
	book := model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Book: model.Book{Title: name, Authors: []string{author}, ASIN: asin, Length: length},
		Files: []model.BookFile{{File: m4b}}}
	source := model.File{Name: "1.mp3", Size: 5_000_000, Changed: stamp, Touched: stamp}
	original := model.Original{Name: name, Files: []model.OriginalFile{{File: source, Length: length + extra,
		Said: model.BookSaid{Title: name, Authors: []string{author}, ASIN: asin}}}}

	store := repos.NewOriginals(s.db)
	if err := repos.NewBooks(s.db, shelfName).Put(book); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(original); err != nil {
		t.Fatal(err)
	}
	if verdict == model.CheckOpen {
		return
	}
	check := model.OriginalCheck{Name: name, Library: shelfName, Folder: folder, Verdict: verdict, At: stamp,
		Sources: []model.Measured{{File: source, Length: length + extra}}, M4B: []model.Measured{{File: m4b, Length: length}}}
	if err := store.PutCheck(check); err != nil {
		t.Fatal(err)
	}
}

func TestOriginalsGroups(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	says(t, s.server, originalsPage, "Gerade ist keines da", ">Prüfen</button>")
	says(t, s.server, "/hoerbuecher/"+shelfName+"/wartung", `href="/wartung/originale">Originale<`)

	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	s.stored(t, "Sea", 2*time.Hour, 0, model.CheckOpen)
	s.stored(t, "Rain", 3*time.Hour, 0, model.CheckLength)
	s.stored(t, "Wind", 4*time.Hour, time.Hour, model.CheckOpen)
	if err := repos.NewOriginals(s.db).Put(model.Original{Name: "Notes", Files: nil}); err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string][]string{
		"de": {"Bereit (1)", "Noch nicht geprüft (1)", "Unsicher (1)", "Kein Buch (1)", "Durchgefallen (1)", "In den Papierkorb", "Papierkorb leerst",
			"Der Name passt, die Länge nicht", "Keine Audiodatei darin", "Das Buch ist nicht so lang", "5,0 MB"},
		"en": {"Ready (1)", "Not checked yet (1)", "Unsure (1)", "No book (1)", "Failed (1)", "Move to trash", "empty the trash", "The name fits, the length does not"},
	} {
		status, body := get(t, s.server, originalsPage, lang)
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("%s: no %q", lang, text)
			}
		}
		if status != http.StatusOK || strings.Contains(body, "originals.") || strings.Count(body, `action="`+retirePage+`"`) != 1 {
			t.Errorf("%s: %d", lang, status)
		}
	}

	form := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Author Fog/Fog"}}
	status, body := postBody(t, s.server, retirePage, form)
	for _, text := range []string{"„Fog“ in den Papierkorb legen?", "Originale/Fog", `name="confirm"`, "5,0 MB"} {
		if status != http.StatusOK || !strings.Contains(body, text) {
			t.Errorf("question: %d without %q", status, text)
		}
	}
	form.Set("name", "Sea")
	if status := post(t, s.server, retirePage, form, ""); status != http.StatusSeeOther {
		t.Errorf("not ready: %d", status)
	}
	says(t, s.server, originalsPage+"?grund=notready", "Es ist nicht mehr bereit")
}

// Each reason has its text in both languages.
func TestOriginalsTexts(t *testing.T) {
	keys := []string{"originals.failed.length", "originals.failed.unreadable", "originals.new", "originals.stale"}
	for _, why := range []originals.MatchWhy{originals.WhyNoAudio, originals.WhyNoBook, originals.WhyShut, originals.WhyOdd, originals.WhyOwn, originals.WhyBroken,
		originals.WhyUnheard, originals.WhyMixed, originals.WhyLength, originals.WhyEstimated, originals.WhyNoM4B, originals.WhyNoProof, originals.WhyConflict,
		originals.WhyBooks, originals.WhyNamesakes, originals.WhyOriginals, originals.WhyLibraries, originals.WhyBackup, originals.WhyUnread} {
		keys = append(keys, "originals.why."+string(why))
	}
	for _, why := range []string{"changed", "notready", "busy", "gone"} {
		keys = append(keys, "originals.refused."+why)
	}
	for _, key := range keys {
		for _, lang := range []i18n.Lang{i18n.German, "en"} {
			if i18n.T(lang, key) == key {
				t.Errorf("%s: no %s", lang, key)
			}
		}
	}
}

// Without a sign-in or from another site nothing is shown, checked or moved;
// without backup there is no page.
func TestOriginalsRefused(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	form := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Author Fog/Fog"}, "confirm": {"1"}}
	for _, path := range []string{retirePage, originalsPage + "/pruefen", originalsPage + "/stopp"} {
		if status := post(t, s.server, path, form, "cross-site"); status != http.StatusForbidden {
			t.Errorf("cross-site %s: %d", path, status)
		}
	}
	token := tokens[s.server]
	tokens[s.server] = "none"
	for _, path := range []string{retirePage, originalsPage + "/pruefen"} {
		if status := post(t, s.server, path, form, ""); status != http.StatusSeeOther {
			t.Errorf("signed out %s: %d", path, status)
		}
	}
	if _, body := get(t, s.server, originalsPage, "de"); strings.Contains(body, "Fog") {
		t.Error("signed out: the list shows")
	}
	tokens[s.server] = token
	if list, err := repos.NewChanges(s.db).List(9); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}

	plain := serve(t, testkit.Database(t), library.New(nil, nil, testkit.Folders(t), rules(t)))
	if status, _ := get(t, plain, originalsPage, "de"); status != http.StatusNotFound {
		t.Errorf("without backup: %d", status)
	}
}

// Read-only the button is shut, the check is not.
func TestOriginalsReadOnly(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readOnly, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	says(t, s.server, originalsPage, "Zurzeit ändert Kontor nichts", `disabled>In den Papierkorb`, `btn-accent">Prüfen`)
	form := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Author Fog/Fog"}, "confirm": {"1"}}
	if status := post(t, s.server, retirePage, form, ""); status != http.StatusConflict {
		t.Errorf("%d", status)
	}
}

// sound writes a file of so many seconds of noise.
func sound(t *testing.T, path, seconds string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	source := "aevalsrc=random(0):s=22050:d=" + seconds
	out, err := exec.Command(ffmpeg.Program, "-v", "error", "-f", "lavfi", "-i", source, "-metadata", "album=Fog", "-metadata", "artist=Ann Lee", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
}

// fogSite has one book and its original.
func fogSite(t *testing.T, decoder originals.Decoder) originalsSite {
	t.Helper()
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	return originalsPages(t, decoder, readWrite, func(folders files.Folders) {
		sound(t, filepath.Join(folders[model.RootLibrary], "Ann Lee/Fog/Fog.m4b"), "12")
		sound(t, filepath.Join(folders[model.RootBackup], "Fog/1.mp3"), "12")
	})
}

func TestOriginalsChecking(t *testing.T) {
	s := fogSite(t, waitingDecoder{})
	if status := post(t, s.server, originalsPage+"/pruefen", nil, ""); status != http.StatusSeeOther {
		t.Fatalf("check: %d", status)
	}
	until(t, func() bool {
		_, body := get(t, s.server, originalsPage, "de")
		return strings.Contains(body, "0 von 1")
	})
	says(t, s.server, originalsPage, ">Abbrechen<", "Noch nicht geprüft (1)")
	says(t, s.server, originalsPage+"/stand?pruefen", `"running":true`, `"total":1`)

	post(t, s.server, originalsPage+"/stopp", nil, "")
	until(t, func() bool { return !s.backup.Checking().Running })
	says(t, s.server, originalsPage, "Abgebrochen", ">Prüfen<")
}

// From the check over the button to the undo of the history.
func TestOriginalsMoveAndUndo(t *testing.T) {
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s := fogSite(t, program)
	original := filepath.Join(s.folders[model.RootBackup], "Fog/1.mp3")
	shows := func(text string) {
		t.Helper()
		until(t, func() bool { _, body := get(t, s.server, originalsPage, "de"); return strings.Contains(body, text) })
	}
	post(t, s.server, originalsPage+"/pruefen", nil, "")
	shows("Bereit (1)")

	form := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Ann Lee/Fog"}, "confirm": {"1"}}
	if status := post(t, s.server, retirePage, form, ""); status != http.StatusSeeOther {
		t.Fatalf("retire: %d", status)
	}
	until(t, func() bool { _, err := os.Stat(original); return err != nil })
	shows("Gerade ist keines da")
	if _, body := get(t, s.server, originalsPage, "de"); strings.Contains(body, ">Fog<") {
		t.Error("still listed")
	}
	// Pressed again, as from an old page: nothing to do.
	if status := post(t, s.server, retirePage, form, ""); status != http.StatusSeeOther {
		t.Errorf("again: %d", status)
	}

	list, err := repos.NewChanges(s.db).List(9)
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v, %v", list, err)
	}
	work(t, s.history)
	path := fmt.Sprintf("/verlauf/%d/zuruecknehmen", list[0].ID)
	if status := post(t, s.server, path, url.Values{"confirm": {"1"}}, ""); status != http.StatusSeeOther {
		t.Fatalf("undo: %d", status)
	}
	until(t, func() bool { _, err := os.Stat(original); return err == nil })
	shows("<strong>Fog</strong>")
}

// The list of 1000 originals answers within the budget.
func TestSpeedOriginals(t *testing.T) {
	skipRaced(t)

	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	for i := range 1000 {
		verdict := model.CheckPassed
		if i%4 == 0 {
			verdict = model.CheckOpen
		}
		s.stored(t, fmt.Sprintf("Book %04d", i), time.Hour+time.Duration(i)*time.Minute, 0, verdict)
	}
	says(t, s.server, originalsPage, "Bereit (750)", "Noch nicht geprüft (250)")
	timed(t, s.server, originalsPage)
	timed(t, s.server, originalsPage+"?seite=3&ungeprueft=1")
}

// The state the script asks for says what failed, so that it does not say done.
func TestOriginalsStateFailed(t *testing.T) {
	s := fogSite(t, waitingDecoder{})
	s.stored(t, "Sea", time.Hour, 0, model.CheckPassed) // ready, not on the disk
	says(t, s.server, originalsPage, `class="num">Größe`, `class="num" data-label="Größe"`)
	says(t, s.server, originalsPage+"/stand", `"err":""`)

	form := url.Values{"name": {"Sea"}, "bibliothek": {shelfName}, "ordner": {"Author Sea/Sea"}, "confirm": {"1"}}
	if status := post(t, s.server, retirePage, form, ""); status != http.StatusSeeOther {
		t.Fatalf("retire: %d", status)
	}
	until(t, func() bool {
		_, body := get(t, s.server, originalsPage+"/stand", "de")
		return strings.Contains(body, `"running":false,"read":0,"total":0,"err":"„Sea“ bleibt. `)
	})

	// The mount point of backup is empty: the check fails to read it.
	if err := os.RemoveAll(filepath.Join(s.folders[model.RootBackup], "Fog")); err != nil {
		t.Fatal(err)
	}
	post(t, s.server, originalsPage+"/pruefen", nil, "")
	until(t, func() bool {
		_, body := get(t, s.server, originalsPage+"/stand", "de")
		return strings.Contains(body, "Ist es eingehängt?")
	})
}

// A check that cannot read backup says why once.
func TestOriginalsReasonOnce(t *testing.T) {
	s := fogSite(t, waitingDecoder{})
	if err := os.RemoveAll(filepath.Join(s.folders[model.RootBackup], "Fog")); err != nil {
		t.Fatal(err)
	}
	post(t, s.server, originalsPage+"/pruefen", nil, "")
	until(t, func() bool {
		_, body := get(t, s.server, originalsPage, "de")
		return !strings.Contains(body, "data-scan") && strings.Contains(body, "is it mounted?")
	})
	if _, body := get(t, s.server, originalsPage, "de"); strings.Count(body, "is it mounted?") != 1 {
		t.Errorf("said %d times", strings.Count(body, "is it mounted?"))
	}
}

// What the script puts into a text is taken as it is: given as a string,
// replace would read "$$" in the name of an original as "$".
func TestScriptFillsTextsLiterally(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	_, script := get(t, s.server, "/static/kontor.js", "de")
	all := regexp.MustCompile(`\.replace\("%[a-z]", [^)]*`).FindAllString(script, -1)
	if len(all) == 0 {
		t.Fatal("no text is filled")
	}
	for _, one := range all {
		if !strings.Contains(one, "function") {
			t.Errorf("read as a pattern: %s", one)
		}
	}
}
