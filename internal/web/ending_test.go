package web_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// From the finding to the renamed file, in both languages (#288).
func TestEndingPage(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	album := filepath.Join(folders[model.RootLibrary], "Ann/Fog")
	testkit.Audio(t, filepath.Join(album, "1.flac"), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}})
	if err := os.Rename(filepath.Join(album, "1.flac"), filepath.Join(album, "1.mp3")); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	const ask = "/wartung/endungen"
	page := ask + "?album=Ann%2FFog"
	for lang, want := range map[string]string{"de": "Falsche Dateiendung", "en": "Wrong file ending"} {
		_, list := get(t, server, "/wartung?art=ending", lang)
		if !strings.Contains(list, want) || !strings.Contains(list, "<code>1.mp3</code>: FLAC") || !strings.Contains(list, page) {
			t.Errorf("%s: the finding:\n%s", lang, list)
		}
		_, body := get(t, server, page, lang)
		if !strings.Contains(body, "<code>1.flac</code>") || strings.Contains(body, "ending.") {
			t.Errorf("%s: the page:\n%s", lang, body)
		}
	}

	// shown waits for the page of the album to hold the text.
	shown := func(want string) string {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, body := get(t, server, page, "de"); strings.Contains(body, want) {
				return body
			}
		}
		t.Fatalf("never shown: %s", want)
		return ""
	}
	watching(t, in)
	until(t, queues[in].Serving)
	postBody(t, server, ask, url.Values{"album": {"Ann/Fog"}})
	body := shown("/wartung/endungen/schreiben")
	if !strings.Contains(body, "Navidrome") {
		t.Errorf("no warning of Navidrome:\n%s", body)
	}
	ending, err := lib.Ending("Ann/Fog")
	if err != nil {
		t.Fatal(err)
	}
	postBody(t, server, ask+"/schreiben", url.Values{"album": {"Ann/Fog"}, "change": {strconv.FormatInt(ending.Planned, 10)}})
	shown("jede Endung zum Inhalt")
	if _, err := os.Stat(filepath.Join(album, "1.flac")); err != nil {
		t.Error(err)
	}
}

// A refused edit says why in the owner's language, with the way to correct it.
func TestEditWrongEnding(t *testing.T) {
	server, in, _ := editServer(t, func(dir string) {
		if err := os.Rename(filepath.Join(dir, "1.flac"), filepath.Join(dir, "1.mp3")); err != nil {
			t.Fatal(err)
		}
	})
	watching(t, in)
	until(t, queues[in].Serving)
	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("t.0.TITLE", "Second")
	postLocation(t, server, editPath, form)

	body = editShows(t, server, "Die Endung einer Datei passt nicht")
	if !strings.Contains(body, `href="/wartung/endungen?album=Ann&#43;B%2FFog&#43;%231"`) {
		t.Errorf("no way to the endings:\n%s", body)
	}
}

// The page says why a file keeps its name, and offers nothing then.
func TestEndingPageKeeps(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	file := filepath.Join(folders[model.RootLibrary], "Ann/Fog/1.m4a")
	testkit.Audio(t, file, model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	id3 := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}
	if err := errors.Join(os.Remove(file), os.WriteFile(strings.TrimSuffix(file, ".m4a")+".mp3", append(id3, data...), 0o644)); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}

	watching(t, in)
	until(t, queues[in].Serving)
	for lang, want := range map[string]string{"de": "nicht alle Tags", "en": "not read all tags"} {
		_, body := get(t, server, "/wartung/endungen?album=Ann%2FFog", lang)
		if !strings.Contains(body, want) || strings.Contains(body, `action="/wartung/endungen"`) {
			t.Errorf("%s:\n%s", lang, body)
		}
	}
}
