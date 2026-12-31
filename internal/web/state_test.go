package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// served runs the queue of the inbox alone: no pass forgets the folders a test made up.
func served(t *testing.T, in *inbox.Service) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queues[in].Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	until(t, in.Writes)
}

// tileSays waits until the start page says this of the inbox: on a busy machine a
// slow count holds for a moment (services/menu).
func tileSays(t *testing.T, server *httptest.Server, want string) {
	t.Helper()
	var body string
	for end := time.Now().Add(writesWait); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, "/", "de"); strings.Contains(body, `<span class="text">`+want+`</span>`) {
			return
		}
	}
	t.Fatalf("not %q in\n%s", want, body)
}

// What Kontor will do by itself does not need the owner.
func TestShelfStages(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	served(t, in)
	now := time.Now()
	for _, found := range []model.Found{
		{Folder: "prepare/later", Searched: now, Tries: 1}, // searched again by itself
		{Folder: "preview/moved", Searched: now},           // not searched since its move
		{Folder: "preview/none", Searched: now, Tries: 1},
		{Folder: "preview/shut", Searched: now, Problem: model.FolderProblem{Kind: model.ProblemShut, File: "preview/shut"}},
		{Folder: "auto/sure", Searched: now, Tries: 1, Candidates: []model.Candidate{{Match: 100}}, Damaged: []model.Damaged{}, Misnamed: []model.Misnamed{}}, // imported by itself
	} {
		if err := repos.NewMatches(d).Set(found); err != nil {
			t.Fatal(err)
		}
	}
	tileSays(t, server, "3 in Arbeit, 2 brauchen dich")
}

// The tile follows the queue, also where a job ends without writing anything.
func TestShelfQueue(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	served(t, in)

	const folder = "bootleg/x"
	if err := repos.NewMatches(d).Set(model.Found{Folder: folder, Searched: time.Now().Add(-time.Hour), Tries: 1}); err != nil {
		t.Fatal(err)
	}
	from := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
	preview, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StatePlanned,
		Title: "x", Folder: "Ann/X", Created: time.Now(), Steps: []model.Step{
			{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: "Ann/X/1.flac"}},
			{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "1.flac"}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	get(t, server, "/eingang", "de") // has the library looked at
	tileSays(t, server, "1 bereit")

	// hold blocks the queue, so what is asked next waits, until it is called.
	hold := func() (free func()) {
		release := make(chan struct{})
		free = sync.OnceFunc(func() { close(release) })
		t.Cleanup(free) // else a failed test never ends
		held := func(context.Context) error { <-release; return nil }
		if err := queues[in].Add(jobs.Job{Kind: "test", Run: held}); err != nil {
			t.Fatal(err)
		}
		return free
	}
	shows, form := visit(t, server)
	const button, told = `action="/eingang/einlagern"`, "Kontor ist dran."
	shows("/eingang", button)

	// The folder is not there: each ask is dropped, and nothing is written.
	free := hold()
	form("/eingang/vorschau", url.Values{"folder": {folder}}, http.StatusSeeOther)
	tileSays(t, server, "1 in Arbeit")
	free()
	tileSays(t, server, "1 bereit")

	free = hold()
	form("/eingang/einlagern", url.Values{"folder": {folder}, "change": {strconv.FormatInt(preview, 10)}}, http.StatusSeeOther)
	tileSays(t, server, "1 in Arbeit")
	if body := shows("/eingang", told); strings.Contains(body, button) {
		t.Error("a button to store what waits to be stored")
	}
	free()
	tileSays(t, server, "1 bereit")
}
