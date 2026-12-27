package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
)

// crediting is lackingServer whose release is no soundtrack and credits these.
func crediting(t *testing.T, credits string) *httptest.Server {
	t.Helper()
	const duo = `[{"name": "Test Duo", "joinphrase": "", "artist": {"id": "aaaaaaaa-2222-3333-4444-555555555555", "name": "Test Duo"}}]`
	return renaming(t, strings.NewReplacer(`"secondary-types": ["Soundtrack"]`, `"secondary-types": []`, duo, credits))
}

// The library has the album under the name MusicBrainz leads with, the release
// credits a shorter one and imports write the English one: no second edition is
// taken in by itself (Z-05).
func TestImportSureThirdName(t *testing.T) {
	for _, there := range []string{"Chopin", "Fryderyk Chopin", "Frédéric Chopin"} {
		t.Run(there, func(t *testing.T) {
			a, folders, matches := joinApp(t, "auto/new album")
			withFading(t, a, folders, crediting(t, `[{"name": "Chopin", "joinphrase": "", "artist": {"id": "aaaaaaaa-2222-3333-4444-555555555555",
				"name": "Fryderyk Chopin", "country": "PL", "aliases": [{"locale": "en", "type": "Artist name", "primary": true, "name": "Frédéric Chopin"}]}}]`), 1000)
			later := searchAll(t, a)
			f := stored(t, matches)["auto/new album"]
			if len(f.Candidates) == 0 {
				t.Fatal("nothing found")
			}
			f.Candidates[0].Match, f.Candidates[0].Missing = 100, 0
			f.Candidates = f.Candidates[:1]
			if err := matches.Set(f); err != nil {
				t.Fatal(err)
			}
			album := model.Album{Folder: "Else/Where", Artist: there, Title: f.Candidates[0].Title, ReleaseID: "old", Codec: "mp3", Tracks: 2}
			if err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: album}}); err != nil {
				t.Fatal(err)
			}

			if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
				t.Fatal(err)
			}
			if n, p := carried(t, a), stored(t, matches)["auto/new album"].Problem; n != 0 || !strings.Contains(p, "Else/Where") {
				t.Errorf("%d imports, problem %q", n, p)
			}
		})
	}
}

// An album taken in by another rule for one of its artists can be completed:
// the new tracks read and lie like those there.
func TestJoinMixedNames(t *testing.T) {
	const credits = `[{"name": "久石譲", "joinphrase": " & ", "artist": {"id": "eeeeeeee-2222-3333-4444-555555555555", "name": "久石譲", "country": "JP",
		"aliases": [{"locale": "en", "primary": true, "name": "Joe Hisaishi"}]}},
		{"name": "Česká filharmonie", "joinphrase": "", "artist": {"id": "ffffffff-2222-3333-4444-555555555555", "name": "Česká filharmonie", "country": "CZ",
		"aliases": [{"locale": "en", "type": "Artist name", "primary": true, "name": "Czech Philharmonic"}]}}]`
	for _, artist := range []string{"Joe Hisaishi & Česká filharmonie", "久石譲 & Czech Philharmonic", "Joe Hisaishi & Czech Philharmonic"} {
		t.Run(artist, func(t *testing.T) {
			a, folders, matches := joinApp(t, joinInbox)
			withFading(t, a, folders, crediting(t, credits), 1000)
			searchAll(t, a)
			joinSure(t, matches, joinInbox, 80)
			home := artist + "/[2018] Night Ferry [Limited]"
			partAt(t, a, folders, home, artist)

			got, err := a.inbox.PreviewJoin(context.Background(), joinInbox, testRelease)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.changes.Apply(got.Change.ID); err != nil {
				t.Fatal(err)
			}
			found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: home})
			if err != nil || len(found.Tracks) != 3 {
				t.Fatalf("%d tracks %v, want 3", len(found.Tracks), err)
			}
			for _, track := range found.Tracks {
				if is := track.Tags[model.TagAlbumArtist]; len(is) != 1 || is[0] != artist {
					t.Errorf("%s: %v", track.Place, is)
				}
			}
		})
	}
}
