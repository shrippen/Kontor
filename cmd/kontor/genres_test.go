package main

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// lastFM knows the genres of albums and artists and notes what it is asked.
type lastFM struct {
	album, artist []string
	err           error
	cancel        context.CancelFunc // called on a question, if set
	asked         []string
}

func (l *lastFM) Album(_ context.Context, artist, album string) ([]string, error) {
	l.asked = append(l.asked, artist+" - "+album)
	if l.cancel != nil {
		l.cancel()
	}
	return l.album, l.err
}

func (l *lastFM) Artist(_ context.Context, artist string) ([]string, error) {
	l.asked = append(l.asked, artist)
	return l.artist, l.err
}

// genreTrack writes a track of the inbox folder "new album".
func genreTrack(t *testing.T, inbox, name, albumArtist, genre string) {
	t.Helper()
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {albumArtist}, "ARTIST": {"Ann"}, "TITLE": {name}, "TRACKNUMBER": {name}}
	if genre != "" {
		tags[model.TagGenre] = []string{genre}
	}
	testkit.Audio(t, filepath.Join(inbox, "new album", name+".flac"), tags)
}

// genresBelow is the genres of the tracks below dir, by title.
func genresBelow(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, tags := range tagsBelow(t, dir, ".flac") {
		out = append(out, tags["TITLE"][0]+":"+strings.Join(tags[model.TagGenre], ";"))
	}
	slices.Sort(out)
	return out
}

// Tracks without a genre get the album's, asked once; others keep theirs.
// Undo takes them back.
func TestImportGenres(t *testing.T) {
	folders := testkit.Folders(t)
	inbox := folders[model.RootInbox]
	genreTrack(t, inbox, "1", "Ann", "")
	genreTrack(t, inbox, "2", "Ann", "Jazz")
	genreTrack(t, inbox, "3", "Ann", "")
	a := loudApp(t, folders, nil, plan.TagRules{})
	service := &lastFM{album: []string{"Pop Punk", "Rock"}}
	a.inbox.UseGenres(service)
	before := testkit.Tree(t, inbox)

	id := importAlbum(t, a)
	want := []string{"1:Pop Punk;Rock", "2:Jazz", "3:Pop Punk;Rock"}
	if got := genresBelow(t, folders[model.RootLibrary]); !slices.Equal(got, want) {
		t.Errorf("genres %q, want %q", got, want)
	}
	if !slices.Equal(service.asked, []string{"Ann - Fog"}) {
		t.Errorf("asked %q", service.asked)
	}

	if _, err := a.changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, testkit.Tree(t, inbox)) {
		t.Error("undo leaves another tree")
	}
}

// An album without genres takes the artist's; a collective name is no
// artist. A service that is down holds nothing up.
func TestImportGenresElse(t *testing.T) {
	tests := []struct {
		name, albumArtist string
		service           lastFM
		genre             string
		asked             []string
	}{
		{"artist", "Ann", lastFM{artist: []string{"Rock"}}, "Rock", []string{"Ann - Fog", "Ann"}},
		{"various", "Various Artists", lastFM{artist: []string{"Rock"}}, "", []string{"Various Artists - Fog"}},
		{"soundtrack", "soundtrack", lastFM{artist: []string{"Rock"}}, "", []string{"soundtrack - Fog"}},
		{"down", "Ann", lastFM{err: errors.New("down")}, "", []string{"Ann - Fog"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folders := testkit.Folders(t)
			genreTrack(t, folders[model.RootInbox], "1", tt.albumArtist, "")
			a := loudApp(t, folders, nil, plan.TagRules{})
			a.inbox.UseGenres(&tt.service)

			importAlbum(t, a)
			if got := genresBelow(t, folders[model.RootLibrary]); !slices.Equal(got, []string{"1:" + tt.genre}) {
				t.Errorf("genres %q", got)
			}
			if !slices.Equal(tt.service.asked, tt.asked) {
				t.Errorf("asked %q, want %q", tt.service.asked, tt.asked)
			}
		})
	}
}

// An answer is kept: the second preview asks nothing.
func TestGenresKept(t *testing.T) {
	folders := testkit.Folders(t)
	genreTrack(t, folders[model.RootInbox], "1", "Ann", "")
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.inbox.Remember(repos.NewAnswers(a.db), time.Hour, time.Hour)
	service := &lastFM{album: []string{"Rock"}}
	a.inbox.UseGenres(service)

	for range 2 {
		if _, err := a.inbox.Preview(context.Background(), "new album", "", model.OriginOwner); err != nil {
			t.Fatal(err)
		}
	}
	if len(service.asked) != 1 {
		t.Errorf("asked %q", service.asked)
	}
}

// The owner's rules count for genres too.
func TestGenresRules(t *testing.T) {
	folders := testkit.Folders(t)
	genreTrack(t, folders[model.RootInbox], "1", "Ann", "")
	rules, err := plan.NewTagRules(settings.Tags{Ignore: []string{"GENRE"}})
	if err != nil {
		t.Fatal(err)
	}
	a := loudApp(t, folders, nil, rules)
	a.inbox.UseGenres(&lastFM{album: []string{"Rock"}})

	importAlbum(t, a)
	if got := genresBelow(t, folders[model.RootLibrary]); !slices.Equal(got, []string{"1:"}) {
		t.Errorf("genres %q", got)
	}
}

// A cancel stops the preview.
func TestGenresCancelled(t *testing.T) {
	folders := testkit.Folders(t)
	genreTrack(t, folders[model.RootInbox], "1", "Ann", "")
	a := loudApp(t, folders, nil, plan.TagRules{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.inbox.UseGenres(&lastFM{cancel: cancel})

	if _, err := a.inbox.Preview(ctx, "new album", "", model.OriginOwner); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
}
