package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// importLinked imports "new album" as the release in file and returns the
// tags of the first track as filed.
func importLinked(t *testing.T, folders map[model.Root]string, file, ext string) map[string][]string {
	t.Helper()
	data, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(data) }))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)

	found, err := a.inbox.Preview(context.Background(), "new album", "11111111-2222-3333-4444-555555555555", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(found.Change.ID); err != nil {
		t.Fatal(err)
	}
	tags, err := taglib.ReadTags(filepath.Join(folders[model.RootLibrary], "Soundtracks/[2018] Night Ferry/01.01  Test Duo - Harbour"+ext))
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func expectTags(t *testing.T, got map[string][]string, want map[string]string) {
	t.Helper()
	for name, value := range want {
		var values []string
		if value != "" {
			values = []string{value}
		}
		if !slices.Equal(got[name], values) {
			t.Errorf("%s: %q, want %q", name, got[name], values)
		}
	}
}

// The release's links become tags of each file (E-19).
func TestImportWritesLinks(t *testing.T) {
	for _, ext := range []string{".flac", ".mp3", ".m4a"} {
		t.Run(ext, func(t *testing.T) {
			folders := testkit.Folders(t)
			testkit.Album(t, folders, "new album", ext, 2)
			config(t, folders, false)

			expectTags(t, importLinked(t, folders, "links.json", ext), map[string]string{
				"DISCOGS_ALBUMID":   "1234567",
				"BANDCAMP_ALBUM_ID": "https://testduo.bandcamp.com/album/night-ferry",
				"SPOTIFY_ALBUM_ID":  "0aBcDeFgHiJkLmNoPqRsT1",
				"DEEZER_ALBUM_ID":   "7654321",
				"BEATPORT_ALBUM_ID": "2468",
				"TIDAL_ALBUM_ID":    "13579",
			})
		})
	}
}

// linkedFolders is an inbox album whose first track has IDs already.
func linkedFolders(t *testing.T) map[model.Root]string {
	t.Helper()
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	track := filepath.Join(folders[model.RootInbox], "new album", "track 1.flac")
	own := map[string][]string{"DISCOGS_ALBUMID": {"1"}, "DEEZER_ALBUM_ID": {"2"}, "TIDAL_ALBUM_ID": {"3"}}
	if err := taglib.WriteTags(track, own, 0); err != nil {
		t.Fatal(err)
	}
	config(t, folders, false)
	return folders
}

// Without a link the file's tag stays (O-8).
func TestImportKeepsUnlinked(t *testing.T) {
	expectTags(t, importLinked(t, linkedFolders(t), "release.json", ".flac"), map[string]string{
		"DISCOGS_ALBUMID": "1", "DEEZER_ALBUM_ID": "2", "TIDAL_ALBUM_ID": "3",
	})
}

// The owner's tag rules hold for the IDs too.
func TestImportLinksUnderRules(t *testing.T) {
	folders := linkedFolders(t)
	file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rules := "tags:\n  keep: [discogs_albumid]\n  ignore: [spotify_album_id, deezer_album_id]\n  remove: [tidal_album_id]\n"
	own, _, _ := strings.Cut(string(text), "\ntags:") // the example's rules go
	if err := os.WriteFile(file, []byte(own+"\n"+rules), 0o600); err != nil {
		t.Fatal(err)
	}

	expectTags(t, importLinked(t, folders, "links.json", ".flac"), map[string]string{
		"DISCOGS_ALBUMID": "1", "DEEZER_ALBUM_ID": "2", "SPOTIFY_ALBUM_ID": "", "TIDAL_ALBUM_ID": "",
		"BEATPORT_ALBUM_ID": "2468",
	})
}
