package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// bookServices are those a test made itself, by their database.
var bookServices = map[*sql.DB]*books.Service{}

// stuckJoiner is half done until it is stopped.
type stuckJoiner struct{ started chan struct{} }

func (j stuckJoiner) Join(ctx context.Context, _ []ffmpeg.Part, _ []model.Chapter, _ string, progress func(time.Duration)) error {
	progress(time.Hour)
	close(j.started)
	<-ctx.Done()
	return ctx.Err()
}

const fogArrival = "auto/Audiobooks/#1 Fog?"

// arrivals is a server with books in the inbox of a library.
type arrivals struct {
	server *httptest.Server
	books  *books.Service
	queue  *jobs.Queue
	joiner stuckJoiner
	inbox  string
	db     *sql.DB
	novels files.Folders
	music  files.Folders
	anew   func() *httptest.Server // another over the same, that has not counted yet
}

func newArrivals(t *testing.T) arrivals {
	t.Helper()
	return arrivalsBy(t, "$author/$title/$title")
}

// arrivalsBy is newArrivals with another path rule for the library.
func arrivalsBy(t *testing.T, rule string) arrivals {
	t.Helper()
	const name = "Novels & Plays"
	d, folders := testkit.Database(t), testkit.Folders(t)
	inbox := folders[model.RootInbox]
	fog := filepath.Join(inbox, fogArrival, "b.m4b")
	testkit.Audio(t, fog, model.Tags{"ALBUM": {"<Fog>"}, "ARTIST": {"Lee, Ann; Cy"}, "COMMENT": {"Wet.\n\nVery."}, "LANGUAGE": {"german"}})
	testkit.Pictures(t, fog, 1)
	for name, text := range map[string]string{".rest/2.mp3": "x", ".rest/<note>.txt": "x", "._b.m4b": "a Mac was here"} {
		file := filepath.Join(inbox, fogArrival, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"loose.m4b", "Sea/one/1.mp3", "Sea/two/1.mp3"} {
		testkit.Audio(t, filepath.Join(inbox, "auto/Audiobooks", file), nil)
	}

	byPath, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: rule}}})
	if err != nil {
		t.Fatal(err)
	}
	novels := testkit.Folders(t)
	novels[model.RootInbox], novels[model.RootWork] = inbox, filepath.Join(t.TempDir(), "work")
	changes := change.New(repos.NewChanges(d).Of(name), repos.NewMark(d).Of(name), apply.New(novels, apply.Writable), novels)
	music := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{model.MusicLibrary: music, name: changes}).Adopt(name); err != nil {
		t.Fatal(err)
	}
	a := arrivals{inbox: inbox, db: d, novels: novels, music: folders, queue: jobs.New(), joiner: stuckJoiner{make(chan struct{})}}
	a.books = books.New([]books.Library{{Name: name, Folders: novels, Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name),
		Inbox: "auto/Audiobooks", Paths: byPath, Changes: changes}})
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: a.queue, Joiner: a.joiner})
	keep(t, bookServices, d, a.books)
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a.anew = func() *httptest.Server {
		server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
		return server
	}
	a.server = a.anew()
	return a
}

// serve lets the asks be carried out, as without the read-only switch.
func (a arrivals) serve(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !a.queue.Serving() {
		time.Sleep(time.Millisecond)
	}
}

// idle waits until nothing is asked for a book.
func (a arrivals) idle(folder string) books.Arrival {
	for {
		found, err := a.books.Arrival(folder)
		if err != nil || (!found.Building && !found.Storing) {
			return found
		}
		time.Sleep(time.Millisecond)
	}
}

func (a arrivals) page(t *testing.T, path string, want ...string) string {
	t.Helper()
	status, body := get(t, a.server, path, "de")
	if status != http.StatusOK {
		t.Fatalf("%s: %d", path, status)
	}
	for _, text := range want {
		if !strings.Contains(body, text) {
			t.Errorf("%s: no %q", path, text)
		}
	}
	return body
}

func arrivalAt(what, folder string) string {
	return "/eingang/hoerbuch" + what + "?" + url.Values{"folder": {folder}}.Encode()
}

func fogForm() url.Values {
	form := url.Values{"folder": {fogArrival}, "titel": {" Fog "}, "autoren": {"Lee, Ann"}, "sprecher": {"Bob; Eve"}, "reihe": {"Water"}, "teil": {"2"},
		"jahr": {"2020"}, "asin": {"b000000001"}, "sprache": {"german"}, "beschreibung": {"Dry.\r\n\r\nVery."},
		"untertitel": {"A Tale"}, "verlag": {"Fog House"}}
	for name := range form {
		form.Set("war."+name, "another text")
	}
	return form
}

// A book of the inbox is told from the music, with what its files say and
// what is wrong with it. While read-only there is nothing to press.
func TestArrivalPages(t *testing.T) {
	a := newArrivals(t)
	fog := arrivalAt("", fogArrival)
	a.page(t, "/eingang", "Hörbuch · 0:0", strings.ReplaceAll(fog, "+", "&#43;"), "liegt in keinem Ordner")
	body := a.page(t, fog, "Hörbuch für Novels &amp; Plays", `value="&lt;Fog&gt;"`, `value="Lee, Ann; Cy"`, `value="german"`, "Wet.\n\nVery.", "Eine fertige m4b", "nur lesen")
	if strings.Contains(body, ">Vorschau</button>") {
		t.Error("read-only, and a button")
	}
	// What the m4b will not have goes to the trash too.
	a.page(t, fog, "versteckten Ordnern", "<li><code>.rest/2.mp3</code>", "Versteckte Dateien: 2", "<li><code>.rest/&lt;note&gt;.txt</code>", "<li><code>._b.m4b</code>")
	a.page(t, arrivalAt("", "auto/Audiobooks"), "liegen lose im Ordner", "loose.m4b")
	a.page(t, arrivalAt("", "auto/Audiobooks/Sea"), "nicht wie CDs heißen", "one/1.mp3")
	a.page(t, arrivalAt("/cover", fogArrival))
	if status, _ := get(t, a.server, arrivalAt("", "auto/Audiobooks/gone"), "de"); status != http.StatusNotFound {
		t.Errorf("gone: %d", status)
	}
	if status := post(t, a.server, "/eingang/hoerbuch/vorschau", fogForm(), "same-origin"); status != http.StatusConflict {
		t.Errorf("a preview while read-only: %d", status)
	}
}

// A folder named in an old encoding: the list leads to its page, which says why.
func TestArrivalBadName(t *testing.T) {
	a := newArrivals(t)
	const bad = "auto/Audiobooks/B\xfccher"
	if err := os.Rename(filepath.Join(a.inbox, "auto/Audiobooks/Sea"), filepath.Join(a.inbox, bad)); err != nil {
		t.Skip("the file system wants UTF-8")
	}
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a.page(t, "/eingang", "B%FCcher", "Name nicht UTF-8")
	a.page(t, arrivalAt("", bad), "nicht in UTF-8", `B\xfccher`)
}

// The owner's fields make the preview, and the page that shows it takes the
// book in.
func TestArrivalStored(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	fog := arrivalAt("", fogArrival)
	wrong := fogForm()
	wrong.Set("jahr", "soon")
	if status := post(t, a.server, "/eingang/hoerbuch/vorschau", wrong, "same-origin"); status != http.StatusBadRequest {
		t.Errorf("a wrong year: %d", status)
	}
	if status, to := postLocation(t, a.server, "/eingang/hoerbuch/vorschau", fogForm()); status != http.StatusSeeOther || to != fog {
		t.Fatalf("preview: %d %s", status, to)
	}
	found := a.idle(fogArrival)
	if found.Change == nil {
		t.Fatalf("no preview: %v", found.Failed)
	}
	a.page(t, fog, "Lee, Ann/Fog/Fog.m4b", "Bob; Eve", `value="B000000001"`, "Dry.\n\nVery.", "Neue Vorschau", "Einlagern")
	a.page(t, "/eingang", "Vorschau bereit")

	store := url.Values{"folder": {fogArrival}, "change": {strconv.FormatInt(found.Change.ID, 10)}}
	if status, to := postLocation(t, a.server, "/eingang/hoerbuch/einlagern", store); status != http.StatusSeeOther || to != "/eingang" {
		t.Fatalf("store: %d %s", status, to)
	}
	a.idle(fogArrival)
	if strings.Contains(a.page(t, "/eingang"), "Fog") {
		t.Error("taken in, but still on the page")
	}
}

// A file that lacks only its last moment is named beside the preview, and with
// the change.
func TestArrivalFrayed(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	post(t, a.server, "/eingang/hoerbuch/vorschau", fogForm(), "same-origin")
	found := a.idle(fogArrival)
	if found.Change == nil {
		t.Fatalf("no preview: %v", found.Failed)
	}
	if _, err := a.db.Exec("UPDATE changes SET doubts = ? WHERE id = ?", `[{"kind":"frayed","name":"<1>.mp3"}]`, found.Change.ID); err != nil {
		t.Fatal(err)
	}

	const note = "fehlt höchstens der letzte Augenblick"
	a.page(t, arrivalAt("", fogArrival), note, "<code>&lt;1&gt;.mp3</code>")
	a.page(t, fmt.Sprint("/verlauf/", found.Change.ID), note, "<code>&lt;1&gt;.mp3</code>")
}

// A book with a problem is not offered its old preview.
func TestArrivalFlaw(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	const store = `action="/eingang/hoerbuch/einlagern"`
	fog := arrivalAt("", fogArrival)
	post(t, a.server, "/eingang/hoerbuch/vorschau", fogForm(), "same-origin")
	if found := a.idle(fogArrival); found.Change == nil {
		t.Fatalf("no preview: %v", found.Failed)
	}
	a.page(t, fog, store)
	if err := os.Symlink("nowhere", filepath.Join(a.inbox, fogArrival, "link")); err != nil {
		t.Fatal(err)
	}
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if body := a.page(t, fog, "nicht alles lesen"); strings.Contains(body, store) || strings.Contains(body, ">Vorschau</h2>") {
		t.Error("a preview to store beside the problem")
	}
}

// A joining shows how far it is and can be stopped.
func TestArrivalStopped(t *testing.T) {
	const sea = "auto/Audiobooks/Sea"
	a := newArrivals(t)
	a.serve(t)
	form := fogForm()
	form.Set("folder", sea)
	if status, _ := postLocation(t, a.server, "/eingang/hoerbuch/vorschau", form); status != http.StatusSeeOther {
		t.Fatalf("preview: %d", status)
	}
	<-a.joiner.started
	a.page(t, arrivalAt("", sea), "data-scan=", "100 %", "Zusammenfügen abbrechen")
	a.page(t, arrivalAt("/stand", sea), `{"running":true,"read":100,"total":100,"err":""}`)
	if status, _ := postLocation(t, a.server, "/eingang/hoerbuch/abbrechen", url.Values{"folder": {sea}}); status != http.StatusSeeOther {
		t.Errorf("stop: %d", status)
	}
	if found := a.idle(sea); found.Change != nil || found.Failed != nil {
		t.Errorf("stopped: %v %v", found.Change, found.Failed)
	}
}

// Without music the line of the keys names what works for audiobooks.
func TestArrivalKeysNamed(t *testing.T) {
	body := newArrivals(t).page(t, "/eingang", "<kbd>J</kbd>", "<kbd>↵</kbd> Hörbuch öffnen</p>")
	body, _, _ = strings.Cut(body, `<dialog class="dialog" id="keys"`) // lists all, see kontor.css
	if strings.Contains(body, "<kbd>9</kbd>") {
		t.Error("names keys of the music")
	}
}
