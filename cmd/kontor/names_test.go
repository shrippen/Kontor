package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"kontor/internal/model"
)

// doctorsServer is lackingServer with an album of an artist whose name is
// Latin and has another English alias.
func doctorsServer(t *testing.T) *httptest.Server {
	t.Helper()
	return renaming(t, strings.NewReplacer(`"secondary-types": ["Soundtrack"]`, `"secondary-types": []`,
		`"name": "Test Duo"}`, `"name": "Die Ärzte", "aliases": [{"locale": "en", "primary": true, "name": "The Doctors"}]}`))
}

// czechServer is doctorsServer with an artist of CZ.
func czechServer(t *testing.T) *httptest.Server {
	t.Helper()
	return renaming(t, strings.NewReplacer(`"secondary-types": ["Soundtrack"]`, `"secondary-types": []`,
		`"name": "Test Duo"}`, `"name": "Česká filharmonie", "country": "CZ", "aliases": [{"locale": "en", "type": "Artist name", "primary": true, "name": "Czech Philharmonic"}]}`))
}

// With the preset of artist_language an import, a replacement and a completion write the
// English name of an artist in another script or of another country, and leave a
// Latin one without a country, whatever the album in the library is tagged with.
func TestEnglishNamesWritten(t *testing.T) {
	const joe, doctors = "Joe Hisaishi", "Die Ärzte"
	for name, c := range map[string]struct {
		server    func(*testing.T) *httptest.Server
		mode, old string // old: the album artist of the album in the library
		want      string
	}{
		"import, other script":  {kanjiServer, "import", "", joe},
		"import, Latin":         {doctorsServer, "import", "", doctors},
		"import, Latin of CZ":   {czechServer, "import", "", "Czech Philharmonic"},
		"replace, other script": {kanjiServer, "replace", "久石譲", joe},
		"replace, Latin":        {doctorsServer, "replace", doctors, doctors},
		"join, other script":    {kanjiServer, "join", joe, joe},
		"join, Latin":           {doctorsServer, "join", doctors, doctors},
	} {
		t.Run(name, func(t *testing.T) {
			a, folders, matches := joinApp(t, joinInbox)
			withFading(t, a, folders, c.server(t), 1000)
			searchAll(t, a)
			joinSure(t, matches, joinInbox, 80)
			if c.old != "" {
				partAt(t, a, folders, c.old+"/[2018] Night Ferry [Limited]", c.old)
			}

			ctx := context.Background()
			preview, err := a.inbox.Preview(ctx, joinInbox, testRelease, model.OriginOwner)
			switch c.mode {
			case "replace":
				preview, err = a.inbox.PreviewReplace(ctx, joinInbox, testRelease)
			case "join":
				preview, err = a.inbox.PreviewJoin(ctx, joinInbox, testRelease)
			}
			if err != nil {
				t.Fatal(err)
			}
			written := 0
			for _, step := range preview.Change.Steps {
				for _, tag := range []string{model.TagAlbumArtist, model.TagArtist} {
					is := step.After[tag]
					if step.Kind != model.StepCopy || len(is) == 0 {
						continue
					}
					written++
					if is[0] != c.want {
						t.Errorf("%s of %s: %v, want %s", tag, step.To, is, c.want)
					}
				}
			}
			if written == 0 {
				t.Errorf("no name written: %+v", preview.Change.Steps)
			}
		})
	}
}
