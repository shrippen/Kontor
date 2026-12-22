package web_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A folder whose release is in the library shows which album and both
// sounds side by side, in both languages; a folder without shows no table
// (E-10).
func TestInboxThere(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	flac := model.Audio{Codec: "flac", SampleRate: 96000, BitDepth: 24}
	row := func(n int) model.TrackRow {
		return model.TrackRow{Track: model.Track{Length: 3 * time.Minute, Audio: flac}, Name: "0" + string(rune('0'+n)) + ".flac", Number: n}
	}
	err = repos.NewAlbums(d).Put([]model.Entry{{
		Album:  model.Album{Folder: "Bo/[2001] Sea", ReleaseID: "rel-1", Tracks: 2, Expected: 3},
		Tracks: []model.TrackRow{row(1), row(2)},
	}})
	if err != nil {
		t.Fatal(err)
	}

	lossy := model.Sound{Tracks: 3, Codec: "mpeg", SampleRate: 44100, Bitrate: 192, Length: 12*time.Minute + 5*time.Second}
	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Sea", Sound: lossy, Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Tracks: 3, Match: 97.5}}},
		{Folder: "preview/Unsearched", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Tracks: 3, Match: 97.5}}},
		{Folder: "preview/Fresh", Sound: lossy, Candidates: []model.Candidate{{ReleaseID: "rel-9", Title: "Fresh", Artist: "Bo", Tracks: 3, Match: 97.5}}},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	for lang, want := range map[string][]string{
		"de": {"Schon in der Bibliothek: Bo/[2001] Sea", `<th scope="col">Bibliothek</th>`, `<th scope="col">Eingang</th>`, `<th scope="row">Titel</th>`,
			"<td>2 von 3</td>", "<td>3 von 3</td>", "<td>flac</td>", "<td>mpeg</td>", "<td>96 kHz, 24 bit</td>", "<td>44,1 kHz, 192 kbit/s</td>", "<td>6:00</td>", "<td>12:05</td>"},
		"en": {"Already in the library: Bo/[2001] Sea", `<th scope="col">Library</th>`, `<th scope="col">Inbox</th>`, `<th scope="row">Tracks</th>`,
			"<td>2 of 3</td>", "<td>3 of 3</td>", "<td>96 kHz, 24 bit</td>", "<td>44.1 kHz, 192 kbit/s</td>"},
	} {
		_, body := get(t, server, "/eingang", lang)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: %q missing:\n%s", lang, w, body)
			}
		}
		if n := strings.Count(body, "<tbody><tr><th scope=\"row\">"); n != 1 {
			t.Errorf("%s: %d tables, want 1 (preview/Unsearched has the line only, preview/Fresh nothing)", lang, n)
		}
		if n := strings.Count(body, " Bo/[2001] Sea</p>"); n != 2 {
			t.Errorf("%s: %d lines of the album, want 2 (with and without sound)", lang, n)
		}
	}
}
