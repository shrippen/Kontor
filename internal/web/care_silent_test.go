package web_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// silent is a server with a book to look after and all read, so the maintenance is calm.
func silent(t *testing.T) (sides, *httptest.Server) {
	t.Helper()
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)
	return s, server
}

// careSays wants each maintenance page to say all of these, or to be calm for none.
func careSays(t *testing.T, server *httptest.Server, lang string, says ...string) {
	t.Helper()
	calms := map[string]string{"de": calm, "en": "None of it is urgent"}
	for _, path := range []string{"/wartung", carePage} {
		_, body := get(t, server, path, lang)
		if strings.Contains(body, calms[lang]) != (len(says) == 0) {
			t.Errorf("%s: calm should be %v\n%s", path, len(says) == 0, body)
		}
		if n := strings.Count(body, `<p class="sub"><a href="`); n != len(says) {
			t.Errorf("%s: %d lines, want %q\n%s", path, n, says, body)
		}
		for _, one := range says {
			if !strings.Contains(body, `<p class="sub"><a href="`+one+`</a></p>`) {
				t.Errorf("%s: no %q\n%s", path, one, body)
			}
		}
	}
}

// A change that is running is told once it is known that nobody is at it.
func TestCareInterrupted(t *testing.T) {
	_, server := silent(t)
	log := repos.NewChanges(databases[server])
	id, err := log.Add(model.Change{Kind: model.ChangeImport, Title: "Sea", Folder: "Ann/Sea", State: model.StateRunning, Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	careSays(t, server, "de")

	if err := libraries[inboxes[server]][model.MusicLibrary].NoteCut(); err != nil {
		t.Fatal(err)
	}
	careSays(t, server, "de", "/verlauf/1\">Eine Änderung ist nicht zu Ende")
	careSays(t, server, "en", "/verlauf/1\">One change is not over")
	if _, body := get(t, server, "/verlauf/1", "de"); !strings.Contains(body, "Wurde unterbrochen.") || strings.Contains(body, "interrupted") {
		t.Errorf("the link does not lead to why\n%s", body)
	}

	if err := log.SetState(id, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	careSays(t, server, "de")
}

// An album whose import failed is told until it got in, but not while a job is at it.
func TestCareImportFailed(t *testing.T) {
	_, server := silent(t)
	d := databases[server]
	log, matches, queue := repos.NewChanges(d), repos.NewMatches(d), queues[inboxes[server]]
	served(t, inboxes[server])
	for i, state := range []model.ChangeState{model.StateFailed, model.StateFailed, model.StateUndone, model.StatePlanned} {
		folder := fmt.Sprintf("auto/%d", i)
		from := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
		if err := matches.Set(model.Found{Folder: folder, Searched: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(model.Change{Kind: model.ChangeImport, Folder: "Ann/" + folder, State: state, Created: time.Now(),
			Steps: []model.Step{{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: "Ann/" + folder + "/1.flac"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	careSays(t, server, "de", `/eingang">2 Alben ließen sich nicht einlagern`)
	careSays(t, server, "en", `/eingang">2 albums could not be imported`)

	free := make(chan struct{})
	if err := queue.Add(jobs.Job{Kind: "inbox.store", Key: "auto/1", Run: func(context.Context) error { <-free; return nil }}); err != nil {
		t.Fatal(err)
	}
	careSays(t, server, "de", `/eingang">Ein Album ließ sich nicht einlagern`)
	close(free)

	if err := matches.Drop([]string{"auto/1"}); err != nil {
		t.Fatal(err)
	}
	if err := log.SetState(1, model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	careSays(t, server, "de")
}

// An album of the library whose last change failed is told until another change of it
// worked. What only failed on the way in, or belongs to no album any more, is not.
func TestCareChangeFailed(t *testing.T) {
	s, server := silent(t)
	log := repos.NewChanges(databases[server])
	add := func(kind model.ChangeKind, folder string, state model.ChangeState) {
		t.Helper()
		if _, err := log.Add(model.Change{Kind: kind, Folder: folder, State: state, Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Sea"}}, {Album: model.Album{Folder: "Ann/Rain"}}}); err != nil {
		t.Fatal(err)
	}
	add(model.ChangeEdit, "Ann/Gone", model.StateFailed)
	add(model.ChangeImport, "Ann/Sea", model.StateFailed)
	careSays(t, server, "de")

	add(model.ChangeEdit, "Ann/Sea", model.StateFailed) // 3
	careSays(t, server, "de", `/verlauf/3">Bei einem Album ist die letzte Änderung gescheitert`)
	add(model.ChangeEdit, "Ann/Sea", model.StatePlanned)
	add(model.ChangeUndo, "Ann/Rain", model.StateFailed)
	careSays(t, server, "de", `/verlauf/3">Bei 2 Alben ist die letzte Änderung gescheitert`)
	careSays(t, server, "en", `/verlauf/3">The last change of 2 albums failed`)

	add(model.ChangeEdit, "Ann/Sea", model.StateApplied)
	add(model.ChangeEdit, "Ann/Rain", model.StateApplied)
	careSays(t, server, "de")
}

// With no finding, a page with something to tell does not say that there is nothing to do.
func TestCareNothingToDo(t *testing.T) {
	s, server := newSides(t)
	musicRead(s)
	const nothing = "Nichts zu tun"
	if _, body := get(t, server, "/wartung", "de"); !strings.Contains(body, nothing) {
		t.Fatalf("no use\n%s", body)
	}
	if _, err := repos.NewChanges(databases[server]).Add(model.Change{Kind: model.ChangeEdit, Folder: "Ann/Sea", State: model.StateStuck, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, server, "/wartung", "de"); strings.Contains(body, nothing) || !strings.Contains(body, "Eine Änderung ist nicht zu Ende") {
		t.Errorf("nothing to do, says the page\n%s", body)
	}
}

// The tile of the start page says that all is in order only where the maintenance may.
func TestTileTroubles(t *testing.T) {
	// A book with nothing to be tidied up is there, so the start page has its tiles.
	const fine, wrong, nothing = "Alles in Ordnung.", "Etwas hat nicht geklappt.", "Nichts zu tun"
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ASIN": {"B0ABCDEFGH"}})
	s.file(s.shelf, "Ann/Fog/cover.jpg", string(testkit.Cover(t)))
	musicRead(s)
	d := databases[server]
	agree := func(want bool) {
		t.Helper()
		_, start := get(t, server, "/", "de")
		_, care := get(t, server, "/wartung", "de")
		if strings.Contains(start, fine) != want || strings.Contains(start, wrong) == want || strings.Contains(care, nothing) != want {
			t.Errorf("in order: want %v on both\n%s\n%s", want, start, care)
		}
	}
	agree(true)

	log := repos.NewChanges(d)
	for _, c := range []model.Change{
		{Kind: model.ChangeEdit, State: model.StateStuck},
		{Kind: model.ChangeImport, State: model.StateRunning}, // and interrupted
		{Library: "Novels", Kind: model.ChangeText, State: model.StateFailed},
	} {
		c.Folder, c.Created = "Ann/Fog", time.Now()
		id, err := log.Of(c.Library).Add(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := libraries[inboxes[server]][model.MusicLibrary].NoteCut(); err != nil {
			t.Fatal(err)
		}
		agree(false)
		if err := log.SetState(id, model.StateApplied, ""); err != nil {
			t.Fatal(err)
		}
		agree(true)
	}
}

// A book whose last change failed is told like an album, where it is: one that could not
// be moved is still in its old folder.
func TestCareBookFailed(t *testing.T) {
	_, server := silent(t)
	log := repos.NewChanges(databases[server]).Of("Novels")
	add := func(kind model.ChangeKind, from, to string, state model.ChangeState) {
		t.Helper()
		if _, err := log.Add(model.Change{Library: "Novels", Kind: kind, Folder: to, Replaces: from, State: state, Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	const book, one = "Ann/Fog", `">Bei einem Hörbuch ist die letzte Änderung gescheitert`
	add(model.ChangeImport, "", book, model.StateFailed) // the inbox tells
	add(model.ChangeText, "", "Bob/Gone", model.StateFailed)
	add(model.ChangeMove, "Bob/Gone", book, model.StateFailed) // another book, that did not come
	careSays(t, server, "de")

	add(model.ChangeMove, book, "Ann/Box/Fog", model.StateFailed) // 4
	careSays(t, server, "de", "/verlauf/4"+one)
	careSays(t, server, "en", `/verlauf/4">The last change of one audiobook failed`)
	add(model.ChangeMove, "Bob/Sea", book, model.StateFailed) // is about neither
	add(model.ChangeText, "", book, model.StateFailed)        // 6, of the same book
	careSays(t, server, "de", "/verlauf/6"+one)
	add(model.ChangeText, "", book, model.StateApplied)
	careSays(t, server, "de")

	add(model.ChangeUndo, "Ann/Old", book, model.StateFailed) // 8, of a move: it stays
	careSays(t, server, "de", "/verlauf/8"+one)
	add(model.ChangeMove, book, "Ann/New", model.StateApplied)
	add(model.ChangeUndo, book, "Ann/New", model.StateApplied) // there and back
	careSays(t, server, "de")
}

// The history calls a change that was interrupted so wherever it shows it, alone or
// in a run, and not running.
func TestHistoryInterrupted(t *testing.T) {
	_, server := silent(t)
	log := repos.NewChanges(databases[server])
	for _, run := range []int64{0, 5, 5} {
		if _, err := log.Of("Novels").Add(model.Change{Library: "Novels", Kind: model.ChangeMove, Title: "Sea", Folder: "Ann/Sea", Replaces: "Bob/Sea", State: model.StateRunning, Run: run, Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	pages := func(want, not string) {
		t.Helper()
		for path, count := range map[string]int{"/verlauf": 3, "/verlauf?durchgang=5&bibliothek=Novels": 2, "/verlauf/1": 1} {
			_, body := get(t, server, path, "de")
			body = strings.ToLower(body)
			if n := strings.Count(body, want); n < count {
				t.Errorf("%s: %q %d times, want %d\n%s", path, want, n, count, body)
			}
			if strings.Contains(body, not) {
				t.Errorf("%s: %q\n%s", path, not, body)
			}
		}
	}
	pages("läuft", "unterbrochen</span>")

	if err := libraries[inboxes[server]][model.MusicLibrary].NoteCut(); err != nil {
		t.Fatal(err)
	}
	pages("unterbrochen", "läuft")
	if _, body := get(t, server, "/verlauf", "de"); !strings.Contains(body, ">2 unterbrochen</span>") || strings.Contains(body, "laufen") {
		t.Errorf("not told of the run\n%s", body)
	}
	if _, body := get(t, server, "/verlauf/1", "de"); pageTitle(body) != "Unterbrochen: Sea verschieben" || strings.Contains(body, "Das ist vorgesehen") {
		t.Errorf("title %q, or still to come\n%s", pageTitle(body), body)
	}
}
