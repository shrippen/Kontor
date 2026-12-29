package web_test

import (
	"context"
	"database/sql"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// Every kind of job has words and a place on the page of the activity.
func TestActivityKinds(t *testing.T) {
	for _, kind := range declaredKinds(t) {
		text := web.JobText(kind)
		if text == "" {
			t.Errorf("no words for %q", kind)
			continue
		}
		for _, lang := range []i18n.Lang{"de", "en"} {
			if key := "activity.job." + text; i18n.T(lang, key) == key {
				t.Errorf("%s: no %s", lang, key)
			}
		}
	}
}

// Every row of words is of a kind of job there is: none waits for one.
func TestActivityNoSpareKinds(t *testing.T) {
	declared := declaredKinds(t)
	for _, kind := range web.JobKinds() {
		if !slices.Contains(declared, kind) {
			t.Errorf("words for %q, a kind nobody declares", kind)
		}
	}
}

// The progress of a run hangs on its row of words, which the tests above hold
// to the services: no second list of names that a renamed job would miss.
func TestActivityProgressKinds(t *testing.T) {
	want := []jobs.Kind{"download", "fix", "library.loudness", "library.many.run", "originals",
		"originals.retire-all", "preview", "scan"}
	if got := slices.Sorted(slices.Values(web.CountingKinds())); !slices.Equal(got, want) {
		t.Errorf("counting %v, want %v", got, want)
	}
}

// declaredKinds are the kinds of jobs the services declare.
func declaredKinds(t *testing.T) []jobs.Kind {
	t.Helper()
	declared := regexp.MustCompile(`jobs\.Kind += "([^"]+)"`)
	var found []jobs.Kind
	err := filepath.WalkDir("../services", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		code, err := os.ReadFile(path)
		for _, hit := range declared.FindAllStringSubmatch(string(code), -1) {
			found = append(found, jobs.Kind(hit[1]))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) < 40 {
		t.Fatalf("only %d kinds found", len(found))
	}
	return found
}

// A job of pictures names its album or artist and leads there, never by its
// key.
func TestActivityPictureJobs(t *testing.T) {
	const folder = "Ann/[1994] Fog & Sea"
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], folder, "01.flac"),
		model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"}, "MUSICBRAINZ_ALBUMARTISTID": {pictureArtist}, "TITLE": {"Harbour"}})
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, lib, folders, nil)
	queue := queues[in]
	defer serveQueue(t, queue)("library.look", library.AlbumOwner(folder))()

	artist := library.Artist{ID: pictureArtist}
	own, images := library.Artist{ID: pictureArtist, Folder: "Ann"}, library.Artist{ID: pictureArtist, Images: true}
	for kind, keys := range map[jobs.Kind][]string{
		"library.look":     {artist.Owner()},
		"library.pictures": {folder, own.Key(), images.Key()},
	} {
		for _, key := range keys {
			if err := queue.Add(jobs.Job{Kind: kind, Key: key, Run: func(context.Context) error { return nil }}); err != nil {
				t.Fatal(err)
			}
		}
	}

	_, body := get(t, server, "/laeuft", "de")
	_, list, _ := strings.Cut(body, "data-activity-list")
	// Each row links under "what" and names it under "about".
	leads := func(to, name string) int {
		row := `href="` + regexp.QuoteMeta(to) + `">[^<]*</a></td>\s*<td[^>]*>` + regexp.QuoteMeta(name) + `<`
		return len(regexp.MustCompile(row).FindAllString(list, -1))
	}
	if n := leads("/album/Ann/%5B1994%5D%20Fog%20&amp;%20Sea", "Fog &amp; Sea"); n != 2 {
		t.Errorf("%d of 2 jobs lead to the album:\n%s", n, list)
	}
	if n := leads(portraitAt, "Ann"); n != 3 {
		t.Errorf("%d of 3 jobs lead to the artist:\n%s", n, list)
	}
	for _, key := range []string{"album:", "artist:", "artists:", ">" + pictureArtist} {
		if strings.Contains(list, key) {
			t.Errorf("shows the key %q", key)
		}
	}
}

// busyScan has the pages show a scan until end is called.
func busyScan(t *testing.T, lib *library.Service) (end func()) {
	t.Helper()
	release, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		lib.ScanWithin(context.Background(), func(func() error) error {
			<-release
			return nil
		})
	}()
	end = sync.OnceFunc(func() {
		close(release)
		<-done
	})
	t.Cleanup(end)
	until(t, func() bool { return lib.Progress().Running })
	return end
}

// The sign goes on asking when the strip of a scan lost the server.
func TestActivityStripLost(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	end := busyScan(t, lib)
	server := serve(t, d, lib)
	var lost atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stand" && lost.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		inner.ServeHTTP(w, r)
	})

	b := signedIn(t, server, "/")
	b.wait(`document.querySelector("[data-scan-reload]")?.hidden === false`)
	end()
	b.wait(`document.querySelector("[data-activity-sign] .pill").dataset.state === "off"`)
}

// The strip of a scan asks nothing in a hidden tab, and at once back in it.
func TestActivityStripHidden(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	busyScan(t, lib)
	server := serve(t, d, lib)
	requests := counted(server)

	b := signedIn(t, server, "/")
	b.wait(`document.querySelector(".scan-strip[data-scan]") && document.readyState === "complete"`)
	b.eval(`window.hid = true; Object.defineProperty(document, "hidden", {get: () => window.hid}); document.dispatchEvent(new Event("visibilitychange"))`)
	time.Sleep(500 * time.Millisecond) // what was under way is in
	before := requests.of("GET /stand")
	time.Sleep(3 * time.Second)
	if after := requests.of("GET /stand"); after != before {
		t.Errorf("a hidden page asked %d times", after-before)
	}

	b.eval(`window.hid = false; document.dispatchEvent(new Event("visibilitychange"))`)
	time.Sleep(time.Second) // less than the two seconds between asking
	if requests.of("GET /stand") == before {
		t.Error("back on the page, it did not ask at once")
	}
	b.noErrors()
}

// oneAlbum is a database, the folders and a catalogue with one album.
func oneAlbum(t *testing.T) (*sql.DB, files.Folders, *library.Service) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/[1994] Fog & Sea/01.flac"),
		model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Harbour"}})
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	return d, folders, lib
}

// Without work the sign is quiet and the page says so.
func TestActivityIdle(t *testing.T) {
	server := site(t)
	_, body := get(t, server, "/", "de")
	for _, want := range []string{`href="/laeuft" data-activity-sign aria-label="Kontor ruht"`, `data-state="off"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/: no %q", want)
		}
	}
	code, body := get(t, server, "/laeuft", "de")
	if code != http.StatusOK || !strings.Contains(body, "Nichts läuft und nichts wartet.") || !strings.Contains(body, "activity.js") {
		t.Errorf("/laeuft: %d %s", code, body)
	}
	if _, body = get(t, server, "/stand", "en"); !strings.Contains(body, `"activity":{"running":0,"waiting":0,"label":"Kontor is idle"}`) {
		t.Error("/stand: " + body)
	}
}

// What runs and waits is counted, named and, in a long queue, cut.
func TestActivityBusy(t *testing.T) {
	d, folders, lib := oneAlbum(t)
	server, in := serveInbox(t, d, lib, folders, nil)
	queue := queues[in]
	serveQueue(t, queue)("library.edit", "Ann/[1994] Fog & Sea")
	add := func(kind jobs.Kind, key string, run func(context.Context) error) {
		t.Helper()
		if err := queue.Add(jobs.Job{Kind: kind, Key: key, Run: run}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"one", "two", "three", "four", "five", "six", "seven"} {
		add("inbox.preview", "auto/"+name, func(context.Context) error { return nil })
	}

	_, body := get(t, server, "/", "de")
	for _, want := range []string{`aria-label="Kontor arbeitet: 1 läuft, 7 warten"`, `data-state="run" aria-hidden="true">8<`, "activity.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("/: no %q", want)
		}
	}

	_, body = get(t, server, "/laeuft", "de")
	for _, want := range []string{"Tags schreiben", `href="/album/Ann/%5B1994%5D%20Fog%20&amp;%20Sea"`, ">Fog &amp; Sea<",
		"Vorschau erstellen", ">five<", "und 2 weitere", "is-indeterminate"} {
		if !strings.Contains(body, want) {
			t.Errorf("/laeuft: no %q", want)
		}
	}
	for _, not := range []string{">six<", "auto/", "inbox.preview", "library.edit"} {
		if strings.Contains(body, not) {
			t.Errorf("/laeuft: shows %q", not)
		}
	}
	if _, body = get(t, server, "/stand", "de"); !strings.Contains(body, `"running":1,"waiting":7`) {
		t.Error("/stand: " + body)
	}
}

// A download in line is work too, by its name.
func TestActivityDownload(t *testing.T) {
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	if _, err := repos.NewDownloads(d).Add(model.Download{Artist: "Bo", Title: "Quiet", State: model.DownloadRunning, Done: 1, Total: 4}); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, server, "/laeuft", "de")
	for _, want := range []string{"Herunterladen", "Bo – Quiet", `aria-valuenow="25"`, "1 läuft"} {
		if !strings.Contains(body, want) {
			t.Errorf("/laeuft: no %q", want)
		}
	}
}

// choresAt are the runs at work a test has its pages show, by database.
var choresAt = map[*sql.DB][]model.Chore{}

// The runs Kontor does by itself count and are named like the others.
func TestActivityChores(t *testing.T) {
	for _, chore := range model.Chores {
		if web.ChoreLink(chore) == "" {
			t.Errorf("%s: no page", chore)
		}
		for _, lang := range []i18n.Lang{"de", "en"} {
			if key := "activity.chore." + string(chore); i18n.T(lang, key) == key {
				t.Errorf("%s: no %s", lang, key)
			}
		}
	}

	d, _, lib := oneAlbum(t)
	keep(t, choresAt, d, []model.Chore{model.ChoreSound, model.ChoreBackup})
	server := serve(t, d, lib)
	_, body := get(t, server, "/laeuft", "de")
	for _, want := range []string{"Kontor arbeitet: 2 laufen", "Dateien auf Schäden prüfen", "Sicherung", `href="/gesundheit"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/laeuft: no %q", want)
		}
	}
}

// Renewing volumes shows on the shelf of the first library of audiobooks.
func TestActivityVolumesLink(t *testing.T) {
	d, _, lib := oneAlbum(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Plays": testkit.Folders(t), "Novels": testkit.Folders(t)})
	keep(t, choresAt, d, []model.Chore{model.ChoreVolumes})
	server := serve(t, d, lib)

	_, body := get(t, server, "/laeuft", "de")
	if want := `<a href="/hoerbuecher/Novels">Fehlende Bände erneuern</a>`; !strings.Contains(body, want) {
		t.Errorf("/laeuft: no %s", want)
	}
}

// An idle page asks now and then, so that the sign comes on by itself; a
// hidden one never.
func TestActivityWakes(t *testing.T) {
	demand(t)
	d, folders, lib := oneAlbum(t)
	server, in := serveInbox(t, d, lib, folders, nil)
	start := serveQueue(t, queues[in])
	requests := counted(server)

	// The minute of the quiet page passes at once.
	b := openChrome(t)
	b.german()
	b.call("Page.enable", nil)
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `{
		const wait = setTimeout;
		window.asked = [];
		window.setTimeout = (run, ms) => { window.asked.push(ms); return wait(run, Math.min(ms, 100)) };
	}`})
	b.visit(server, "/")
	b.wait(`document.querySelector("[data-activity-sign]") && window.asked.includes(60000)`)
	release := start("library.edit", "Ann/[1994] Fog & Sea")
	defer release()
	b.wait(`document.querySelector("[data-activity-sign]").title === "Kontor arbeitet: 1 läuft"`)

	b.eval(`Object.defineProperty(document, "hidden", {get: () => true}); document.dispatchEvent(new Event("visibilitychange"))`)
	time.Sleep(500 * time.Millisecond) // what was under way is in
	before := requests.of("GET /stand")
	time.Sleep(time.Second)
	if after := requests.of("GET /stand"); after != before {
		t.Errorf("a hidden page asked %d times", after-before)
	}
	b.noErrors()
}

// The header of a phone stays one line, also with a number of two digits;
// signing out is under "more" there, without a script too.
func TestActivityHeader(t *testing.T) {
	d, folders, lib := oneAlbum(t)
	server, in := serveInbox(t, d, lib, folders, nil)
	start := serveQueue(t, queues[in])
	defer start("library.edit", "Ann/[1994] Fog & Sea")()
	for range 11 {
		if err := queues[in].Add(jobs.Job{Kind: "inbox.preview", Key: "auto/Fog", Run: func(context.Context) error { return nil }}); err != nil {
			t.Fatal(err)
		}
	}

	_, body := get(t, server, "/", "de")
	bottom := body[strings.Index(body, `<nav class="bottom-nav"`):]
	if !strings.Contains(bottom, `<form method="post" action="/abmelden"><button>Abmelden</button></form>`) {
		t.Error("no way to sign out on a phone")
	}

	demand(t)
	b := signedIn(t, server, "/")
	for _, width := range []int{360, 390, 1280} {
		b.window(width, 800)
		b.visit(server, "/")
		b.wait(`innerWidth === ` + strconv.Itoa(width) + ` && document.querySelector("[data-activity-sign] .pill").textContent === "12" && document.fonts.status === "loaded"`)
		// One line: what is in the header overlaps in height, and fits.
		if b.eval(`(() => {
			const parts = [...document.querySelectorAll(".nav-brand, .nav-tools > *")].filter(e => e.getClientRects().length);
			const boxes = parts.map(e => e.getBoundingClientRect());
			return Math.max(...boxes.map(r => r.top)) < Math.min(...boxes.map(r => r.bottom))
				&& Math.max(...boxes.map(r => r.right)) <= innerWidth;
		})()`) != true {
			t.Errorf("%d px: the header breaks", width)
		}
	}
	b.noErrors()
}

// Signed out, neither the page nor the sign tell anything.
func TestActivitySignedOut(t *testing.T) {
	server := site(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, path := range []string{"/laeuft", "/stand"} {
		res, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Errorf("%s: %d without a sign-in", path, res.StatusCode)
		}
	}
	res, err := client.Get(server.URL + "/anmelden")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	page, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("/anmelden: %d %v", res.StatusCode, err)
	}
	for _, not := range []string{"data-activity-sign", "activity.js"} {
		if strings.Contains(string(page), not) {
			t.Errorf("/anmelden: has %q", not)
		}
	}
}

// The sign and the list follow the work by themselves, until none is left.
func TestActivityLive(t *testing.T) {
	demand(t)
	d, folders, lib := oneAlbum(t)
	server, in := serveInbox(t, d, lib, folders, nil)
	queue := queues[in]
	start := serveQueue(t, queue)

	release := start("library.edit", "Ann/[1994] Fog & Sea")
	b := signedIn(t, server, "/")
	b.wait(`document.querySelector("[data-activity-sign]").title === "Kontor arbeitet: 1 läuft"`)
	release()
	b.wait(`document.querySelector("[data-activity-sign]").title === "Kontor ruht"`)

	release = start("library.edit", "Ann/[1994] Fog & Sea")
	b.visit(server, "/laeuft")
	b.wait(`document.querySelector("[data-activity-list] tbody a")`)
	release()
	b.wait(`!document.querySelector("[data-activity-list] tbody") && document.querySelector("[data-activity-list] .empty")`)
	b.wait(`document.querySelector("[data-activity-sign] .pill").dataset.state === "off"`)
	b.noErrors()
}

// serveQueue serves a queue until the test ends. start queues a job that runs
// until release is called.
func serveQueue(t *testing.T, queue *jobs.Queue) (start func(jobs.Kind, string) (release func())) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return func(kind jobs.Kind, key string) func() {
		t.Helper()
		begun, end := make(chan struct{}), make(chan struct{})
		if err := queue.Add(jobs.Job{Kind: kind, Key: key, Run: func(ctx context.Context) error {
			close(begun)
			select {
			case <-end:
			case <-ctx.Done():
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
		<-begun
		return func() { close(end) }
	}
}

// Asks about series lead to the shelf of their library.
func TestActivityVolumes(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	defer serveQueue(t, queues[in])("volumes.all", "Novels")()
	if err := queues[in].Add(jobs.Job{Kind: "volumes.one", Key: "Novels\x00the sea", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, "/laeuft", "de")
	if n := strings.Count(body, `href="/hoerbuecher/Novels">Bände bei Audible abfragen</a>`); n != 2 || strings.Contains(body, "the sea") {
		t.Errorf("%d of 2 lead to the shelf:\n%s", n, body)
	}
}

// A job for one book leads to its form and says its folder, no more.
func TestActivityBookEdit(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	defer serveQueue(t, queues[in])("edit", "Novels/Ann/Fog")()
	if err := queues[in].Add(jobs.Job{Kind: "edit.write", Key: "Novels/Ann/Sea", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, "/laeuft", "de")
	for _, want := range []string{
		`href="/hoerbuecher/Novels/bearbeiten/Ann/Fog">Buchänderung vorbereiten</a>`,
		`href="/hoerbuecher/Novels/bearbeiten/Ann/Sea">Buch ändern</a>`, "Fog", "Sea",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Contains(body, "Novels/Ann/Fog<") {
		t.Error("the page shows the key")
	}
}
