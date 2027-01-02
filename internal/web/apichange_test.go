package web_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/health"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

func writerOf(t *testing.T, server *httptest.Server) string {
	t.Helper()
	secret, err := signIns[server].NewToken("writer", model.TokenWrites, "")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

// A script reads the preview of a waiting album and has exactly that one
// imported; a token that may only read, or another number, does not.
func TestAPIConfirm(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	reader, writer := tokenOf(t, server), writerOf(t, server)
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	pageHas(t, server, storeForm)

	var id any
	_, list := call(t, server, http.MethodGet, "/api/v1/inbox", reader, "")
	for _, item := range list["items"].([]any) {
		if folder := item.(map[string]any); folder["folder"] == "bootleg/Live" {
			id = folder["preview"]
		}
	}
	path := fmt.Sprintf("/api/v1/inbox/previews/%v", id)
	res, got := call(t, server, http.MethodGet, path, reader, "")
	steps, _ := got["steps"].([]any)
	if res.StatusCode != http.StatusOK || got["folder"] != "bootleg/Live" || got["album"] != "old album – Old Artist" || got["stale"] != false || got["originals"] != 3.0 || got["warnings"] == nil || len(steps) == 0 {
		t.Fatalf("preview: %d %v", res.StatusCode, got)
	}

	for _, wrong := range []struct {
		path, secret string
		want         int
	}{
		{path, reader, http.StatusForbidden},
		{path, "", http.StatusUnauthorized},
		{path + "0", writer, http.StatusNotFound},
		{"/api/v1/inbox/previews/0", writer, http.StatusBadRequest},
		{"/api/v1/inbox/previews/x", writer, http.StatusBadRequest},
	} {
		if res, _ := call(t, server, http.MethodPost, wrong.path+"/confirm", wrong.secret, ""); res.StatusCode != wrong.want {
			t.Errorf("%s: %d, want %d", wrong.path, res.StatusCode, wrong.want)
		}
	}

	if res, got := call(t, server, http.MethodPost, path+"/confirm", writer, ""); res.StatusCode != http.StatusAccepted || got["queued"] != true {
		t.Fatalf("confirm: %d %v", res.StatusCode, got)
	}
	waitGone(t, server, ":bootleg/Live\"")
}

// The switch holds for scripts too.
func TestAPIWritesReadOnly(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	for _, path := range []string{"/api/v1/history/1/undo", "/api/v1/inbox/previews/1/confirm"} {
		if res, got := call(t, server, http.MethodPost, path, writerOf(t, server), ""); res.StatusCode != http.StatusConflict {
			t.Errorf("%s: %d %v, want 409", path, res.StatusCode, got)
		}
	}
}

// A change goes back alone; one of a run and one below a newer change do not.
func TestAPIUndo(t *testing.T) {
	d := testkit.Database(t)
	changed(t, d)
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: "B/b.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "C/b.flac"}}
	ofRun := model.Change{Kind: model.ChangeMove, State: model.StateApplied, Folder: "C", Run: 5, Steps: []model.Step{step}}
	if _, err := repos.NewChanges(d).Add(ofRun); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)
	reader, writer := tokenOf(t, server), writerOf(t, server)

	undo := func(id int, secret string) int {
		res, _ := call(t, server, http.MethodPost, fmt.Sprintf("/api/v1/history/%d/undo", id), secret, "")
		return res.StatusCode
	}
	for name, got := range map[string][2]int{
		"reader": {undo(1, reader), http.StatusForbidden}, "unknown": {undo(9, writer), http.StatusNotFound}, "of a run": {undo(2, writer), http.StatusConflict},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %d, want %d", name, got[0], got[1])
		}
	}
	if got := undo(1, writer); got != http.StatusAccepted {
		t.Errorf("undo: %d, want 202", got)
	}
}

// Taken back, a book that left auto lies there again and may go in by itself:
// the page warns of that, so a script is refused.
func TestAPIUndoLeftAuto(t *testing.T) {
	d := testkit.Database(t)
	const name = "Novels"
	keep(t, bookFolders, d, map[string]files.Folders{name: testkit.Folders(t)})
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "auto/Novels/Fog/1.mp3"}, To: model.Place{Root: model.RootInbox, Rel: "preview/Novels/Fog/1.mp3"}}
	moved := model.Change{Library: name, Kind: model.ChangeMove, State: model.StateApplied, Folder: "preview/Novels/Fog", Steps: []model.Step{step}}
	if _, err := repos.NewChanges(d).Of(name).Add(moved); err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	until(t, queues[in].Serving)

	if res, got := call(t, server, http.MethodPost, "/api/v1/history/1/undo", writerOf(t, server), ""); res.StatusCode != http.StatusConflict || !strings.Contains(fmt.Sprint(got["error"]), "go back to auto") {
		t.Errorf("%d %v, want 409 because of auto", res.StatusCode, got)
	}
}

// Inbox and preview tell a script what the page warns of.
func TestAPIWarnings(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "auto/Sea", Damaged: []model.Damaged{{File: "1.flac", What: model.Cut}}}); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewMatches(d).Set(model.Found{Folder: "auto/Tea", Problem: model.FolderProblem{Kind: model.ProblemOther, Text: "stands here since no try"}}); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	_, list := call(t, server, http.MethodGet, "/api/v1/inbox", tokenOf(t, server), "")
	warnings, _ := list["items"].([]any)[0].(map[string]any)["warnings"].([]any)
	if !slices.Contains(warnings, any("damaged")) {
		t.Errorf("warnings %v", warnings)
	}
	if warnings, _ := list["items"].([]any)[1].(map[string]any)["warnings"].([]any); slices.Contains(warnings, any("failed")) {
		t.Errorf("nothing was tried: %v", warnings)
	}
}

func TestAPIBooks(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	const name = "Novels & Plays"
	keep(t, bookFolders, d, map[string]files.Folders{name: folders})
	book := model.BookEntry{Folder: "Ann/#1 Fog", Book: model.Book{Title: "Fog", Authors: []string{"Ann"}, Series: []model.BookSeries{{Name: "Sea", Part: "1"}}}}
	if err := repos.NewBooks(d, name).Put(book); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)), testkit.Folders(t), nil)
	secret := tokenOf(t, server)

	res, got := call(t, server, http.MethodGet, "/api/v1/books?q=fog", secret, "")
	if res.StatusCode != http.StatusOK || got["total"] != 1.0 || got["items"].([]any)[0].(map[string]any)["library"] != name {
		t.Fatalf("list: %d %v", res.StatusCode, got)
	}
	res, got = call(t, server, http.MethodGet, "/api/v1/books/"+url.PathEscape(name)+"/Ann/%231%20Fog", secret, "")
	series, _ := got["series"].([]any)
	if res.StatusCode != http.StatusOK || got["title"] != "Fog" || len(series) != 1 || got["narrators"] == nil || got["chapters"] == nil {
		t.Errorf("one: %d %v", res.StatusCode, got)
	}
	for _, path := range []string{"/api/v1/books?library=None", "/api/v1/books/None/x", "/api/v1/books/" + url.PathEscape(name) + "/x"} {
		if res, _ := call(t, server, http.MethodGet, path, secret, ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, res.StatusCode)
		}
	}
}

func TestAPIHealth(t *testing.T) {
	server := site(t)
	if err := healths[server].Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The count of today goes on beside; of the folders it writes the same.
	store := repos.NewHealth(databases[server])
	if err := errors.Join(store.SetDay("trash:trash", lastMonth().Format(model.DateFormat), 3_000_000), store.SetNote("shut:trash", 1)); err != nil {
		t.Fatal(err)
	}
	healths[server].Heard(model.ServiceMusicBrainz, model.OutsideStatus, http.StatusServiceUnavailable)
	res, got := call(t, server, http.MethodGet, "/api/v1/health", tokenOf(t, server), "")
	disks, _ := got["disks"].([]any)
	unchecked, _ := got["unchecked"].([]any)
	if res.StatusCode != http.StatusOK || got["measured"] != true || len(disks) == 0 || len(unchecked) != 1 || unchecked[0].(map[string]any)["state"] != "missing" {
		t.Fatalf("%d %v", res.StatusCode, got)
	}
	if service := got["services"].([]any)[0].(map[string]any); service["status"] != 503.0 || service["answered"] != nil {
		t.Errorf("service: %v", service)
	}
	if trash := got["trashes"].([]any)[0].(map[string]any); trash["bytes"] == nil || trash["shut_folders"] != 1.0 {
		t.Errorf("trash: %v", trash)
	}
}

// The API says which service has an address that is none.
func TestAPIHealthMisset(t *testing.T) {
	keep(t, healthAs, t, func(p *health.Parts) { p.Misset = []model.OutsideService{model.ServiceNavidrome} })
	server := site(t)

	_, got := call(t, server, http.MethodGet, "/api/v1/health", tokenOf(t, server), "")
	services, _ := got["services"].([]any)
	if len(services) != 2 || services[0].(map[string]any)["misset"] != false || services[1].(map[string]any)["misset"] != true {
		t.Errorf("services: %v", services)
	}
}

// Whoever makes a token on the page ticks whether it may write.
func TestTokenRight(t *testing.T) {
	server := site(t)
	for _, form := range []url.Values{{"name": {"one"}}, {"name": {"two"}, "schreiben": {"ja"}}} {
		if got := post(t, server, "/wartung/zugang", form, "same-origin"); got != http.StatusOK {
			t.Fatalf("new token: %d", got)
		}
	}
	made, err := signIns[server].Tokens()
	if err != nil {
		t.Fatal(err)
	}
	rights := map[string]model.TokenRight{}
	for _, token := range made {
		rights[token.Name] = token.May
	}
	if rights["one"] != model.TokenReads || rights["two"] != model.TokenWrites {
		t.Errorf("rights: %v", rights)
	}
}

// Publisher, language and genres show in the API, the first two on the page of
// the book too. The catalogue keeps no genres of a book: the list is empty.
func TestBookPublisherShown(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	const name = "Novels & Plays"
	keep(t, bookFolders, d, map[string]files.Folders{name: folders})
	book := model.BookEntry{Folder: "Ann/Fog", Book: model.Book{Title: "Fog", Authors: []string{"Ann"},
		Publisher: "Fog <House>", Language: "german", Genres: []string{"Crime"}}}
	if err := repos.NewBooks(d, name).Put(book); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)), testkit.Folders(t), nil)

	res, got := call(t, server, http.MethodGet, "/api/v1/books/"+url.PathEscape(name)+"/Ann/Fog", tokenOf(t, server), "")
	genres, listed := got["genres"].([]any)
	if res.StatusCode != http.StatusOK || got["publisher"] != "Fog <House>" || got["language"] != "german" || !listed || len(genres) != 0 {
		t.Errorf("api: %d %v", res.StatusCode, got)
	}
	says(t, server, editShelf+"/buch/Ann/Fog", "· Fog &lt;House&gt; · german")
}
