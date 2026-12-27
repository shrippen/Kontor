package web_test

import (
	"context"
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
