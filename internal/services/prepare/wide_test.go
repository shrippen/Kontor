package prepare

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const wideID = "11111111-2222-3333-4444-555555555555"

// catalogue answers one query with a release, any other with none, and says
// what it was asked.
func catalogue(t *testing.T, folders files.Folders, answered string) (*Planner, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		if in.URL.Path != "/release" {
			_, _ = out.Write([]byte(`{"id":"` + wideID + `","title":"Fog","artist-credit":[{"name":"Cy","artist":{"id":"cy","name":"Cy"}}],
				"media":[{"tracks":[{"position":1,"title":"One"},{"position":2,"title":"Two"}]}]}`))
			return
		}
		query := in.URL.Query().Get("query")
		asked = append(asked, query)
		if query != answered {
			_, _ = out.Write([]byte(`{"releases":[]}`))
			return
		}
		_, _ = out.Write([]byte(`{"releases":[{"id":"` + wideID + `","title":"Fog","track-count":2}]}`))
	}))
	t.Cleanup(srv.Close)
	return &Planner{folders: folders, mb: testkit.Unpaced(musicbrainz.New(srv.URL, "test")), rules: Rules{Sure: 95}}, &asked
}

// What the exact names do not find is searched wider, each step only if the
// one before found nothing. Such a release is never sure.
func TestWideSearch(t *testing.T) {
	exact := `release:"Fog [Original Soundtrack] (Remastered)" AND artist:"Shop" tracks:2`
	bare := `release:"Fog" AND artist:"Shop" tracks:2`
	byTrack := `release:"Fog" AND artist:"Bo" tracks:2`
	anyone := `release:"Fog" AND tracks:2`

	for name, c := range map[string]struct {
		answered string
		asked    []string
		wide     bool
	}{
		"exact":              {exact, []string{exact}, false},
		"without the suffix": {bare, []string{exact, bare}, true},
		"artist of a track":  {byTrack, []string{exact, bare, byTrack}, true},
		"any artist":         {anyone, []string{exact, bare, byTrack, anyone}, true},
	} {
		t.Run(name, func(t *testing.T) {
			folders := testkit.Folders(t)
			for _, title := range []string{"One", "Two"} {
				testkit.Audio(t, filepath.Join(folders[model.RootInbox], "auto/Fog", title+".flac"), model.Tags{
					model.TagAlbum: {"Fog [Original Soundtrack] (Remastered)"}, model.TagAlbumArtist: {"Shop"},
					model.TagArtist: {"Bo"}, model.TagTitle: {title}})
			}
			p, asked := catalogue(t, folders, c.answered)
			found, _, err := p.Look(context.Background(), "auto/Fog", "", nil, AskAnew)
			if err != nil || len(found) != 1 || found[0].Wide != c.wide {
				t.Fatalf("%+v %v", found, err)
			}
			if !slices.Equal(*asked, c.asked) {
				t.Errorf("asked %q", *asked)
			}
			found[0].Match = 100
			if SureOne(found[0], 95) == c.wide {
				t.Errorf("sure: %v", !c.wide)
			}
		})
	}
}
