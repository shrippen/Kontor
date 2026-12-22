package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// The button that adds the lacking tracks shows only when the album has
// fewer tracks than the release (E-10).
func TestInboxJoin(t *testing.T) {
	server, in, d, _ := replaceWorld(t)
	watching(t, in)
	button := `name="join" value="` + replaceHome + `"`
	err := repos.NewAlbums(d).Put([]model.Entry{{
		Album:  model.Album{Folder: replaceHome, ReleaseID: replaceRelease, Tracks: 2},
		Tracks: []model.TrackRow{{Name: "01.flac", Number: 1}, {Name: "02.flac", Number: 2}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(d)
	found := func(tracks int) {
		t.Helper()
		err := matches.Set(model.Found{Folder: "preview/Sea", Candidates: []model.Candidate{{ReleaseID: replaceRelease, Title: "Sea", Artist: "Bo", Tracks: tracks, Match: 97.5}}})
		if err != nil {
			t.Fatal(err)
		}
	}

	found(2)
	if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, button) {
		t.Errorf("a button for a whole album:\n%s", body)
	}

	found(3)
	for lang, want := range map[string]string{"de": "Fehlende ergänzen (Vorschau)", "en": "Add missing tracks (preview)"} {
		_, body := get(t, server, "/eingang", lang)
		if !strings.Contains(body, button) || !strings.Contains(body, want) {
			t.Errorf("%s: no button %q:\n%s", lang, want, body)
		}
	}
	form := url.Values{"folder": {"preview/Sea"}, "release": {replaceRelease}, "join": {"Else/Where"}}
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("join of another album: %d, want 409", got)
	}
}
