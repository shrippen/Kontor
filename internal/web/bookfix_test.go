package web_test

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const fixPage = "/hoerbuecher/Novels%20&%20Plays/wartung"

// fixing serves a library whose books, folder → desc.txt, are read; its runs
// wait for begin.
func fixing(t *testing.T, texts map[string]string) (server *httptest.Server, service *books.Service, begin func(), root string) {
	t.Helper()
	return fixingBy(t, texts, bookRules())
}

// fixingBy is fixing with other path rules.
func fixingBy(t *testing.T, texts map[string]string, where *paths.Rules) (server *httptest.Server, service *books.Service, begin func(), root string) {
	t.Helper()
	const name = "Novels & Plays"
	d, folders := testkit.Database(t), testkit.Folders(t)
	changes := change.New(repos.NewChanges(d).Of(name), repos.NewMark(d).Of(name), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{name: changes}).Adopt(name); err != nil {
		t.Fatal(err)
	}
	root = folders[model.RootLibrary]
	for folder, text := range texts {
		testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {filepath.Base(folder)}, "ARTIST": {"Ann"}})
		if err := os.WriteFile(filepath.Join(root, folder, "desc.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	queue, looks := jobs.New(), jobs.New()
	service = books.New([]books.Library{{Name: name, Folders: folders, Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name), Paths: where, Changes: changes}})
	service.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: jobs.New(), Fixes: queue, Looks: looks})
	careOf(t, service) // before the first scan, as in the program
	if _, err := service.Scan(t.Context(), name, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	keep(t, bookServices, d, service)
	keep(t, lookQueues, service, looks)

	held := make(chan struct{})
	// Without begin it ends with the test: a job that waits on keeps all of it.
	wait := func(ctx context.Context) error {
		select {
		case <-held:
		case <-ctx.Done():
		}
		return nil
	}
	if err := queue.Add(jobs.Job{Kind: "test", Run: wait}); err != nil {
		t.Fatal(err)
	}
	work(t, queue, looks)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)), testkit.Folders(t), nil)
	libraries[in][name] = changes
	keep(t, inboxes, server, in)
	return server, service, func() { close(held) }, root
}

// work has queues run their jobs until the test ends. It waits for the last
// one: a job still writing keeps the folders of the test from being cleared.
func work(t *testing.T, queues ...*jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	t.Cleanup(func() { cancel(); running.Wait() })
	for _, queue := range queues {
		running.Go(func() { queue.Serve(ctx) })
	}
	for _, queue := range queues {
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
}

// lookQueues holds the queue of each service that fixes for its looks around the books.
var lookQueues = map[*books.Service]*jobs.Queue{}

// inboxes holds the inbox of each server that fixes: watched, it takes single changes back.
var inboxes = map[*httptest.Server]*inbox.Service{}

// says makes sure a page has these texts.
func says(t *testing.T, server *httptest.Server, path string, want ...string) string {
	t.Helper()
	status, body := get(t, server, path, "de")
	for _, text := range want {
		if status != http.StatusOK || !strings.Contains(body, text) {
			t.Errorf("%s: %d, no %q", path, status, text)
		}
	}
	return body
}

// folderList is the list of the books to move, once Kontor has looked around them.
func folderList(t *testing.T, server *httptest.Server, want ...string) string {
	t.Helper()
	const list = fixPage + "?art=book.folder"
	for strings.Contains(says(t, server, list), "/wartung/nachsehen\" aria-live") {
		time.Sleep(time.Millisecond)
	}
	return says(t, server, list, want...)
}

// picked are the values of the ticked boxes of a page, as a browser sends them.
func picked(body string) url.Values {
	out := url.Values{}
	for _, box := range regexp.MustCompile(`name="buch" value="([^"]+)" checked`).FindAllStringSubmatch(body, -1) {
		out.Add("buch", html.UnescapeString(box[1]))
		out.Set("confirm", "1") // as the button has it
	}
	return out
}

// The owner sees each text as it is read elsewhere and as it will be, picks,
// and presses once; the page then says how far it is and what was left out.
func TestFixTexts(t *testing.T) {
	long := strings.Repeat("Nebel. ", 60)
	server, service, begin, root := fixing(t, map[string]string{
		"Ann/A <1> & 2": "F\xfcr <b>K\xe4the</b>", "Ann/B": long + "M\xfcller", "Ann/C": "\x81\xfc", "Ann/D": "K\xe4se"})
	const list = fixPage + "?art=book.desc"
	body := says(t, server, list, "F\ufffdr &lt;b&gt;K\ufffdthe", "Für &lt;b&gt;Käthe", "Nebel. M\ufffdller", "Nebel. Müller", "ist nicht sicher", "Ein Buch wartet auf dich")
	form := picked(body)
	if len(form["buch"]) != 3 {
		t.Fatal(form)
	}

	if _, to := postLocation(t, server, fixPage+"/texte", url.Values{}); to != fixPage+"?art=book.desc&grund=keins&haken=keine" {
		t.Error(to)
	}
	if body := says(t, server, list+"&grund=keins&haken=keine", "Kein Buch ausgewählt"); len(picked(body)) != 0 {
		t.Error("all are ticked again")
	}
	if status, to := postLocation(t, server, fixPage+"/texte", form); status != http.StatusSeeOther || to != list {
		t.Fatal(status, to)
	}
	if _, to := postLocation(t, server, fixPage+"/texte", form); to != list+"&grund=laeuft" {
		t.Errorf("pressed twice: %s", to)
	}
	if body := says(t, server, list, "Bearbeitet: 0 von 3 Büchern", "/wartung/stopp"); len(picked(body)) != 0 {
		t.Error("more can be picked while it runs")
	}
	says(t, server, fixPage+"/stand", `"running":true`, `"total":3`)

	if err := os.WriteFile(filepath.Join(root, "Ann/D/desc.txt"), []byte("\xe4\xe4"), 0o644); err != nil {
		t.Fatal(err)
	}
	begin()
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	if body := says(t, server, list, "2 von 3 Büchern geändert", "liest die geänderten Bücher", "Nicht geändert: 1", "nicht mehr so, wie diese Seite es zeigte"); len(picked(body)) != 0 {
		t.Error("an old list can be picked from")
	}
	if text, _ := os.ReadFile(filepath.Join(root, "Ann/A <1> & 2/desc.txt")); string(text) != "Für <b>Käthe</b>" {
		t.Errorf("%q", text)
	}
	says(t, server, "/verlauf", "Texte von 2 Hörbüchern neu gespeichert")
	says(t, server, "/verlauf/1", "desc.txt")
}

// A run that is stopped leaves the rest as it was, and says so.
func TestFixTextsStopped(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/A": "\xfc"})
	form := picked(says(t, server, fixPage+"?art=book.desc"))
	postLocation(t, server, fixPage+"/texte", form)
	if status, to := postLocation(t, server, fixPage+"/stopp", nil); status != http.StatusSeeOther || to != fixPage {
		t.Error(status, to)
	}
	begin()
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	says(t, server, fixPage, "0 von 1 Büchern geändert", "vorher beendet")
	if text, _ := os.ReadFile(filepath.Join(root, "Ann/A/desc.txt")); string(text) != "\xfc" {
		t.Errorf("%q", text)
	}
}

// A text in UTF-16 is nowhere shown as it reads here, and the page says so. All
// books can be picked or none, and the button is not only below them all.
func TestFixTextsPick(t *testing.T) {
	server, _, _, _ := fixing(t, map[string]string{"Ann/A": "H\x00i\x00!\x00\x20\x00H\x00o\x00", "Ann/B": "\xfc K\xe4se" + strings.Repeat(" und", 99) + " M\xfcller"})
	const list = fixPage + "?art=book.desc"
	body := says(t, server, list, "UTF-16", "Hi! Ho", "Betroffene Zeichen: 3")
	if strings.Count(body, "Hi! Ho") != 1 || strings.Count(body, ">Ausgewählte speichern<") != 1 {
		t.Error("shown as read, or one button")
	}
	if len(picked(body)["buch"]) != 2 {
		t.Error("not all are picked")
	}
	if body = says(t, server, list+"&haken=keine", "Ann/B"); len(picked(body)) != 0 {
		t.Error("some are picked")
	}
}

// The owner sees where each book goes and what its m4b will be called, picks,
// and presses once; the page says what was moved and why the rest was not.
func TestFixFolders(t *testing.T) {
	server, service, begin, root := fixing(t, nil)
	for folder, title := range map[string]string{"Ann/[Fog]": "Fog", "Ann/Sea <1>": "Sea", "Ann/x": "Twice", "Ann/y": "Twice"} {
		testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	const list = fixPage + "?art=book.folder"
	body := folderList(t, server, "a.m4b → Fog.m4b", "Sea &lt;1&gt;", "Stunden dauern", "den Zugang zu den verschobenen", "audiobookshelf", "2 Bücher warten auf dich")
	form := picked(body)
	if len(form["buch"]) != 2 || strings.Count(body, ">Ausgewählte verschieben<") != 1 {
		t.Fatal(form)
	}
	if body = says(t, server, list+"&haken=keine", "a.m4b → Fog.m4b"); len(picked(body)) != 0 {
		t.Error("some are picked")
	}

	if _, to := postLocation(t, server, fixPage+"/verschieben", url.Values{}); to != list+"&grund=keins&haken=keine" {
		t.Error(to)
	}
	if status, to := postLocation(t, server, fixPage+"/verschieben", form); status != http.StatusSeeOther || to != list {
		t.Fatal(status, to)
	}
	if _, to := postLocation(t, server, fixPage+"/verschieben", form); to != list+"&grund=laeuft" {
		t.Errorf("pressed twice: %s", to)
	}
	if err := os.WriteFile(filepath.Join(root, "Ann/Sea <1>/a.m4b"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	begin()
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	if body := says(t, server, list, "1 von 2 Büchern geändert", "Nicht geändert: 1", "nicht mehr so, wie diese Seite es zeigte"); len(picked(body)) != 0 {
		t.Error("an old list can be picked from")
	}
	if _, err := os.Stat(filepath.Join(root, "Ann/Fog/Fog.m4b")); err != nil {
		t.Error(err)
	}
	says(t, server, "/verlauf/1", "Ann/[Fog] → Ann/<ins>Fog</ins>", "Fog verschoben</h1>")
}

// What holds books back is in the list before any run: each file once, with what
// to do by hand, by its real name.
func TestFixFoldersHeld(t *testing.T) {
	server, service, _, root := fixing(t, nil)
	for i, folder := range []string{"Ann/a", "Ann/b", "Ann/c", "Ann/d", "Ann/e", "Ann/f", "Ann/g/Audio", "Bob/x"} {
		testkit.Audio(t, filepath.Join(root, folder, "a.m4b"), model.Tags{"ALBUM": {"Fog " + strconv.Itoa(i)}, "ARTIST": {"Ann"}})
	}
	for _, name := range []string{"Ann/<all>.pdf", "Ann/g/front.png", "Bob/.old/1.mp3"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	body := folderList(t, server, "8 Bücher warten auf dich", "<code>Ann/&lt;all&gt;.pdf</code><br>Betroffene Bücher (7):", "und 2 weitere",
		"lege sie in Ann/g/Audio", "nenne es author.png", "außerhalb von Ann,", "außerhalb von Bob,", "<code>Bob/.old/1.mp3</code>", "wohl ein eigenes Buch")
	if strings.Count(body, "&lt;all&gt;.pdf") != 1 || len(picked(body)["buch"]) != 0 {
		t.Error("named for each book, or offered")
	}
	if strings.Contains(body, "lege sie in Bob/x") {
		t.Error("audio is told to go into a book")
	}
}

// A link to the address the page has only scrolls: the ticks would stay.
func TestFixTextsTicks(t *testing.T) {
	server, service, _, root := fixing(t, map[string]string{"Ann/A": "\xfc"})
	testkit.Audio(t, filepath.Join(root, "Ann/[B]/a.m4b"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	links := regexp.MustCompile(`href="([^"]+)#liste">(Alle|Keins) auswählen`)
	ticked := map[string]int{"Alle": 1, "Keins": 0}
	for _, first := range []string{"?art=book.desc", "?art=book.desc&haken=keine", "?art=book.folder", "?art=book.folder&haken=keine"} {
		page := fixPage + first
		for range 3 {
			found := links.FindAllStringSubmatch(says(t, server, page), -1)
			if len(found) != len(ticked) {
				t.Fatalf("%s: %q", page, found)
			}
			for _, link := range found {
				to := html.UnescapeString(link[1])
				if to == page {
					t.Errorf("%s leads to itself: %s", link[2], to)
				}
				if got := len(picked(says(t, server, to))["buch"]); got != ticked[link[2]] {
					t.Errorf("%s: %d ticked", to, got)
				}
			}
			next := 0
			if strings.Contains(first, "keine") {
				next = 1
			}
			page = html.UnescapeString(found[next][1])
		}
	}
}

// Dots of the text itself are lost elsewhere too; those of the cut are not.
func TestFixTextsDots(t *testing.T) {
	server, _, _, _ := fixing(t, map[string]string{"Ann/A": "Und dann\x85", "Ann/B": "M\xfcller" + strings.Repeat(" und", 99)})
	says(t, server, fixPage+"?art=book.desc", ">Und dann\ufffd<", ">Und dann…<", ">M\ufffdller und", "und u…<")
}

// A run can be taken back from its result and, after a restart too, from each
// of its changes. The page asks first; pressed twice, it is done once.
func TestUndoRun(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/A <1>": "\xfc", "Ann/B": "\xe4"})
	begin()
	const back, all = fixPage + "/zuruecknehmen", "Alle dieses Durchgangs zurücknehmen (2)"
	postLocation(t, server, fixPage+"/texte", picked(says(t, server, fixPage+"?art=book.desc")))
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	says(t, server, fixPage, all, `name="durchgang" value="1"`)
	says(t, server, "/verlauf/1", all, `action="/hoerbuecher/Novels%20&amp;%20Plays/wartung/zuruecknehmen"`)

	status, body := postBody(t, server, back, url.Values{"durchgang": {"1"}})
	for _, want := range []string{"<title>Wartung · Kontor</title>", "Durchgang zurücknehmen?", "noch gelten: 2", "Ann/A &lt;1&gt;", `name="confirm" value="1"`} {
		if status != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%d, no %q", status, want)
		}
	}
	if text, _ := os.ReadFile(filepath.Join(root, "Ann/B/desc.txt")); string(text) != "ä" {
		t.Errorf("not asked yet: %q", text)
	}

	form := url.Values{"durchgang": {"1"}, "confirm": {"1"}}
	if status, to := postLocation(t, server, back, form); status != http.StatusSeeOther || to != fixPage {
		t.Fatal(status, to)
	}
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	if body := says(t, server, fixPage, "zurückgenommen: 2 von 2"); strings.Contains(body, "dieses Durchgangs") {
		t.Error("still a button")
	}
	for _, again := range []url.Values{form, {"durchgang": {"1"}}} {
		if _, to := postLocation(t, server, back, again); to != fixPage+"?grund=zurueck" {
			t.Error(to)
		}
	}
	says(t, server, fixPage+"?grund=zurueck", "nichts mehr zurückzunehmen")
	if text, _ := os.ReadFile(filepath.Join(root, "Ann/B/desc.txt")); string(text) != "\xe4" {
		t.Errorf("%q", text)
	}
}

// What was not taken back is told with the reason, and leads to its change.
func TestUndoRunLeft(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/A": "\xfc", "Ann/B": "\xe4"})
	begin()
	postLocation(t, server, fixPage+"/texte", picked(says(t, server, fixPage+"?art=book.desc")))
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	if err := os.WriteFile(filepath.Join(root, "Ann/A/desc.txt"), []byte("by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	postLocation(t, server, fixPage+"/zuruecknehmen", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	says(t, server, fixPage, "zurückgenommen: 1 von 2", "Nicht zurückgenommen: 1", `<a href="/verlauf/1">Ann/A</a>`, "Kontor überschreibt sie nicht", "<code>Ann/A/desc.txt</code>", "zurücknehmen (1)")

	if status, _ := postBody(t, server, fixPage+"/zuruecknehmen", url.Values{"durchgang": {"x"}}); status != http.StatusBadRequest {
		t.Error(status)
	}
	if status, _ := postBody(t, server, "/hoerbuecher/None/wartung/zuruecknehmen", url.Values{"durchgang": {"1"}, "confirm": {"1"}}); status != http.StatusNotFound {
		t.Error(status)
	}
}

// Of a book that cannot go back the page names the change that came later, the files
// and the book in the way.
func TestUndoRunWhy(t *testing.T) {
	server, service, begin, root := fixing(t, nil)
	begin()
	const library = "Novels & Plays"
	o := tidy{t, root, t.TempDir()}
	scan := func() {
		t.Helper()
		_, err := service.Scan(t.Context(), library, func(look func() error) error { return look() })
		o.must(err)
	}
	o.file("Ann/x/1.m4b", "Fog|Ann")
	o.file("Ann/y/1.m4b", "Sea|Ann")
	o.file("Ann/y/desc.txt", "M\xfcller")
	scan()
	postLocation(t, server, fixPage+"/verschieben", picked(folderList(t, server)))
	careOf(t, service).AwaitFix(t.Context(), library)

	scan()
	postLocation(t, server, fixPage+"/texte", picked(says(t, server, fixPage+"?art=book.desc")))
	careOf(t, service).AwaitFix(t.Context(), library)
	o.file("Ann/Fog/new.pdf", "x")
	o.file("Ann/Fog/z/Zed.m4b", "Zed|") // of no author: it stays
	postLocation(t, server, fixPage+"/zuruecknehmen", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	careOf(t, service).AwaitFix(t.Context(), library)
	says(t, server, fixPage, "zurückgenommen: 0 von 2", "Eine spätere Änderung gilt noch.", `<a href="/verlauf/2">Ann/Sea</a>: <a href="/verlauf/3">`,
		"Seitdem kamen Dateien dazu.", `<a href="/verlauf/1">Ann/Fog</a>: <code>Ann/Fog/new.pdf</code>. Im Weg: <a href="/hoerbuecher/Novels%20&amp;%20Plays/buch/Ann/Fog/z">`)
}

// Before a move goes back, alone or with its run, the page names the later one it had
// better wait for. The history keeps its button.
func TestUndoNewer(t *testing.T) {
	server, service, begin, root := fixing(t, nil)
	begin()
	watching(t, inboxes[server])
	until(t, queues[inboxes[server]].Serving)
	const library = "Novels & Plays"
	o := tidy{t, root, t.TempDir()}
	move := func() {
		t.Helper()
		_, err := service.Scan(t.Context(), library, func(look func() error) error { return look() })
		o.must(err)
		postLocation(t, server, fixPage+"/verschieben", picked(folderList(t, server)))
		careOf(t, service).AwaitFix(t.Context(), library)
	}
	o.file("Ann/Box/x/1.m4b", "Fog|Ann")
	move()
	o.file("Ann/y/1.m4b", "Box|Ann")
	move()

	const hint = `nimm sie besser zuerst zurück: <a href="/verlauf/2">Box verschoben</a>`
	says(t, server, "/verlauf", `action="/verlauf/1/zuruecknehmen"`, `action="/verlauf/2/zuruecknehmen"`)
	for _, c := range []struct {
		path, run string
		hinted    bool
	}{{"/verlauf/1/zuruecknehmen", "", true}, {"/verlauf/2/zuruecknehmen", "", false}, {fixPage + "/zuruecknehmen", "1", true}, {fixPage + "/zuruecknehmen", "2", false}} {
		status, body := postBody(t, server, c.path, url.Values{"durchgang": {c.run}})
		if status != http.StatusOK || !strings.Contains(body, `name="confirm"`) || strings.Contains(body, hint) != c.hinted {
			t.Errorf("%s %s: %d\n%s", c.path, c.run, status, body)
		}
	}

	// The same book was moved on: the files will refuse, the history does not.
	o.file("Ann/Fog/Fog.m4b", "Sun|Ann")
	move()
	says(t, server, "/verlauf", `action="/verlauf/1/zuruecknehmen"`)
	if _, body := postBody(t, server, "/verlauf/1/zuruecknehmen", nil); !strings.Contains(body, `<a href="/verlauf/3">`) {
		t.Errorf("not warned:\n%s", body)
	}
}

// Return on a tick presses the first button of a form. That one only asks, and
// keeps what is ticked.
func TestFixReturnKey(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/A <1>": "\xfc"})
	begin()
	testkit.Audio(t, filepath.Join(root, "Ann/[B]/1.mp3"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
	testkit.Audio(t, filepath.Join(root, "Ann/[B]/2.mp3"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	folderList(t, server, "2 Audiodateien")
	for list, to := range map[string]string{"?art=book.desc": "/texte", "?art=book.folder": "/verschieben"} {
		body := says(t, server, fixPage+list)
		_, form, _ := strings.Cut(body, `class="stack"`)
		form, _, _ = strings.Cut(form, "</form>")
		buttons := regexp.MustCompile(`<button[^>]*>`).FindAllString(form, -1)
		if len(buttons) != 2 || strings.Contains(buttons[0], "confirm") || !strings.Contains(buttons[1], `name="confirm" value="1"`) {
			t.Errorf("%s: %q", list, buttons)
		}

		pressed := picked(body)
		pressed.Del("confirm")
		status, asked := postBody(t, server, fixPage+to, pressed)
		if status != http.StatusOK || !strings.Contains(asked, `value="`+html.EscapeString(pressed.Get("buch"))+`"`) || !strings.Contains(asked, `name="confirm" value="1"`) || !strings.Contains(asked, list+`&amp;haken=keine#liste"`) {
			t.Errorf("%s: %d %s", list, status, asked)
		}
	}
	if now, err := careOf(t, service).Fixing("Novels & Plays"); err != nil || now.Total != 0 {
		t.Errorf("a run began: %+v %v", now, err)
	}
}

// What came into a book since is named to the last file, as the advice is to take
// just these away; so are all the books in it. Of many the rest is folded.
func TestBackNamesAll(t *testing.T) {
	server, service, begin, root := fixing(t, nil)
	testkit.Audio(t, filepath.Join(root, "Ann/[Fog]/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	form := picked(folderList(t, server, "Ann/[Fog]"))
	begin()
	postLocation(t, server, fixPage+"/verschieben", form)
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")

	var want []string
	for i := range 8 {
		want = append(want, "<code>Ann/Fog/"+strconv.Itoa(i)+".pdf</code>")
		if err := os.WriteFile(filepath.Join(root, "Ann/Fog", strconv.Itoa(i)+".pdf"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"P", "Q"} {
		want = append(want, "/Ann/Fog/"+name+"\">Ann/Fog/"+name+"</a>")
		testkit.Audio(t, filepath.Join(root, "Ann/Fog", name, "a.m4b"), nil)
	}
	postLocation(t, server, fixPage+"/zuruecknehmen", url.Values{"durchgang": {"1"}, "confirm": {"1"}})
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	says(t, server, fixPage, append(want, "<details class=\"fold\"><summary>und 3 weitere</summary>")...)
}
