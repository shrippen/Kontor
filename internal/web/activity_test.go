package web_test

import (
	"context"
	"database/sql"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
	declared := regexp.MustCompile(`jobs\.Kind += "([^"]+)"`)
	var found []string
	err := filepath.WalkDir("../services", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		code, err := os.ReadFile(path)
		for _, hit := range declared.FindAllStringSubmatch(string(code), -1) {
			found = append(found, hit[1])
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) < 40 {
		t.Fatalf("only %d kinds found", len(found))
	}
	for _, kind := range found {
		text := web.JobText(jobs.Kind(kind))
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
