package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	liveRow  = `document.querySelector('[data-row="bootleg/Live"]')`
	liveOpen = liveRow + `.querySelector("details.actions").open`
	typedRow = `document.querySelector('[data-row="prepare/Typed"]')`
	said     = `document.querySelector("[data-inbox-said]").textContent`
	// inboxCounts are the numbers at the inbox in the menu: above and in the bar.
	inboxCounts = `[...document.querySelectorAll('.nav-links a[href="/eingang"], .bottom-nav a[href="/eingang"]')].map((a) => a.querySelector(".count")?.textContent ?? "0").join()`
)

// hold keeps the queue of the inbox busy until the returned function is
// called: what is asked meanwhile waits, as a slow run would.
func hold(t *testing.T, in *inbox.Service) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	wait := func(ctx context.Context) error {
		select {
		case <-gate:
		case <-ctx.Done():
		}
		return nil
	}
	if err := queues[in].Add(jobs.Job{Kind: "test.hold", Run: wait}); err != nil {
		t.Fatal(err)
	}
	return func() { close(gate) }
}

// The list says by itself that a preview and then the import are done, and
// renews in place: the open folder stays open (A-06, Q1-01).
func TestInboxLiveDone(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")

	release := hold(t, in)
	b.wait(liveRow)
	b.eval(liveOpen + ` = true`)
	b.eval(liveRow + `.querySelector("[data-preview]").click()`)
	b.wait(liveRow + `?.dataset.doing === "preview"`)
	b.eval(`window.loadedOnce = true; ` + liveOpen + ` = true`)
	release()
	b.wait(said + `.includes("Vorschau fertig: Live")`)
	b.wait(liveRow + `.querySelector('form[action="/eingang/einlagern"]')`)
	b.wait(liveOpen + ` && window.loadedOnce`)
	b.wait(inboxCounts + ` === "2,2"`)

	release = hold(t, in)
	b.eval(liveRow + `.querySelector('form[action="/eingang/einlagern"] button').click()`)
	b.wait(liveRow + `?.dataset.doing === "store"`)
	b.eval(`window.loadedOnce = true`)
	release()
	b.wait(said + `.includes("Eingelagert: Live")`)
	b.wait(`window.loadedOnce`)
	b.wait(inboxCounts + ` === "1,1"`) // the menu goes with the list
	b.noErrors()
}

// The numbers of the menu find their point by its address: one that the page
// shown lacks, as after a restart with other libraries, moves none of them.
func TestInboxLiveMenuGap(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.wait(liveRow)
	b.eval(`document.querySelector(".nav-links a").remove()`) // the first, before the inbox

	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	b.wait(liveRow + `?.querySelector('form[action="/eingang/einlagern"]')`)
	b.wait(inboxCounts + ` === "2,2"`)
	b.noErrors()
}

// The sentence of the inbox names every row: its parts make up what the tab and
// the menu count, also while something is computed.
func TestInboxSentence(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	shows, _ := visit(t, server)
	says := func(sentence string) {
		t.Helper()
		pageHas(t, server, sentence)
		shows("/eingang", sentence, "Alle 2</a>", here("/eingang", "Eingang", "2"))
	}
	preview := func(folder string) {
		post(t, server, "/eingang/vorschau", url.Values{"folder": {folder}}, "same-origin")
	}
	says("2 brauchen dich.")

	release := hold(t, in)
	preview("bootleg/Live")
	says("Eines ist in Arbeit. Eines braucht dich.")

	preview("bootleg/Many")
	says("2 sind in Arbeit.")
	if _, page := get(t, server, "/eingang", "en"); !strings.Contains(page, "2 are in the works.") {
		t.Errorf("not said in English:\n%s", page)
	}

	release()
	says("2 sind bereit.")
}

// typedInbox is inboxWith plus a folder that has a field to type in.
func typedInbox(t *testing.T) (*httptest.Server, *inbox.Service) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 2)
	testkit.Album(t, folders, "prepare/Typed", ".flac", 1)
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"count":0,"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, sungLyrics{}.songs, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	return server, in
}

// What was ticked and typed is not taken away: the page offers to renew.
func TestInboxLiveKeepsTyped(t *testing.T) {
	demand(t)
	server, in := typedInbox(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")

	const box, field = typedRow + `.querySelector("input[name=pick]")`, typedRow + `.querySelector("input[name=source]")`
	b.wait(field)
	b.eval(box + `.click(); ` + field + `.value = "https://example.org/typed"`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	b.wait(said + `.includes("Vorschau fertig: Live")`)
	b.wait(`!document.querySelector("[data-inbox-stale]").hidden`)
	b.wait(box + `.checked && ` + field + `.value === "https://example.org/typed"`)

	// Undone, the list renews by itself.
	b.eval(box + `.click(); ` + field + `.value = ""`)
	b.wait(liveRow + `.querySelector('form[action="/eingang/einlagern"]')`)
	b.wait(`document.querySelector("[data-inbox-stale]").hidden`)
	b.noErrors()
}

// A track of the inbox plays on while the list renews around it.
func TestInboxLiveSound(t *testing.T) {
	demand(t)
	server, _ := hearInbox(t)
	b := signedIn(t, server, "/eingang")
	b.wait(`document.querySelector("details.actions")`)
	b.eval(`window.loadedOnce = true; document.querySelector("details.actions").open = true`)
	b.press("[data-load]")
	b.press("[data-play='0']")
	b.plays()

	// Another page load would show the box; the swap does it by itself.
	b.eval(`document.querySelector("[data-row]").dataset.old = "1"`)
	b.eval(`document.querySelector("[data-inbox]").dataset.inbox = "another"`)
	b.wait(`!document.querySelector("[data-row]").dataset.old`)
	b.wait(`window.loadedOnce && document.querySelector("details.actions").open && document.querySelector("tr[aria-current=true] [data-play='0']")`)
	b.plays()
	b.noErrors()
}

// The stamp changes with what the list shows, and only then.
func TestInboxStamp(t *testing.T) {
	server, in := inboxWith(t)
	stamp := func(query string) string {
		t.Helper()
		_, body := get(t, server, "/eingang/stand"+query, "de")
		var state struct{ Stamp string }
		if err := json.Unmarshal([]byte(body), &state); err != nil || state.Stamp == "" {
			t.Fatalf("no stamp: %v in %q", err, body)
		}
		return state.Stamp
	}
	watching(t, in)
	before := stamp("")

	// A write of the database that shows nowhere in the list.
	if err := in.EndRest(); err != nil {
		t.Fatal(err)
	}
	if now := stamp(""); now != before {
		t.Error("the stamp changed, though the list did not")
	}
	if stamp("?art=hoerbuecher") == before {
		t.Error("the filtered list has the stamp of the whole")
	}

	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	if stamp("") == before {
		t.Error("the stamp is the same with a preview")
	}
}

// slowArchive answers only once the gate is open.
type slowArchive struct {
	*services
	gate chan struct{}
}

func (s slowArchive) List(ctx context.Context, kind, id string) ([]coverart.Image, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
	}
	return s.services.List(ctx, kind, id)
}

// slowCover serves the page of a cover whose search runs until the gate opens.
func slowCover(t *testing.T) (*httptest.Server, slowArchive) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	fogTrack(t, filepath.Join(folders[model.RootLibrary], "Ann/Fog/1.flac"), model.Tags{"TITLE": {"One"}}, nil)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	sources := slowArchive{&services{}, make(chan struct{})}
	looks := jobs.New()
	lib.UsePictures(library.Pictures{Offers: repos.NewOffers(d), Answers: repos.NewAnswers(d), Sources: sources,
		Looks: looks, AnswersFor: time.Hour, MissesFor: time.Hour, Tidy: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); looks.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	until(t, looks.Serving)
	sent(t, server, "/albumcover-suchen/Ann/Fog", nil)
	return server, sources
}

// The page that waits for a search of covers shows the result by itself.
func TestCoverSearchInBrowser(t *testing.T) {
	demand(t)
	server, sources := slowCover(t)

	b := signedIn(t, server, coverAt)
	b.wait(`document.querySelector("[data-await]")`)
	b.eval(`window.loadedOnce = true`)
	close(sources.gate)
	b.wait(`!document.querySelector("[data-await]") && document.querySelector('form[action="/albumcover-suchen/Ann/Fog"]')`)
	b.noErrors()
}
