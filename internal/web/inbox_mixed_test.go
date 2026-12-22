package web_test

import (
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A folder of several albums shows them with their tracks in both
// languages, and a folder of one shows nothing of the kind (E-12).
func TestInboxMixed(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "auto/Mixed", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Best Fit", Artist: "Bo", Tracks: 5, Match: 99}},
			Albums: []model.Group{{Name: "Fog", Tracks: 2}, {Name: "Sea", Tracks: 3}}},
		{Folder: "auto/Single", Albums: []model.Group{{Name: "One", Tracks: 4}}},
		{Folder: "auto/Old"},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	for lang, want := range map[string]string{
		"de": "Mehrere Alben in einem Ordner, auto lagert ihn nicht ein: Fog (2 Titel), Sea (3 Titel)",
		"en": "Several albums in one folder, auto does not store it: Fog (2 tracks), Sea (3 tracks)",
	} {
		_, body := get(t, server, "/eingang", lang)
		if !strings.Contains(body, want) {
			t.Errorf("%s: %q missing:\n%s", lang, want, body)
		}
		if n := strings.Count(body, `callout callout-warn`); n != 1 {
			t.Errorf("%s: %d warnings, want 1 (auto/Single has one album, auto/Old none known)", lang, n)
		}
		if !strings.Contains(body, "Best Fit – Bo") || strings.Contains(body, "several albums") {
			t.Errorf("%s: the best release is missing or the problem is shown:\n%s", lang, body)
		}
	}
}
