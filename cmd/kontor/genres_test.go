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

// genreTrack writes a track of the inbox folder "new album"; more are tags
// besides.
func genreTrack(t *testing.T, inbox, name, albumArtist, genre string, more ...model.Tags) {
	t.Helper()
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {albumArtist}, "ARTIST": {"Ann"}, "TITLE": {name}, "TRACKNUMBER": {name}}
	if genre != "" {
		tags[model.TagGenre] = []string{genre}
	}
	for _, m := range more {
		maps.Copy(tags, m)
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
	a.prep.UseGenres(service)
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
		tags              model.Tags
	}{
		{"artist", "Ann", lastFM{artist: []string{"Rock"}}, "Rock", []string{"Ann - Fog", "Ann"}, nil},
		{"various", "Various Artists", lastFM{artist: []string{"Rock"}}, "", []string{"Various Artists - Fog"}, nil},
		{"various by id", "V.A.", lastFM{artist: []string{"Rock"}}, "", []string{"V.A. - Fog"}, model.Tags{"MUSICBRAINZ_ALBUMARTISTID": {"89ad4ac3-39f7-470e-963a-56509c546377"}}},
		{"soundtrack by type", "Hans", lastFM{artist: []string{"Rock"}}, "", []string{"Hans - Fog"}, model.Tags{model.TagReleaseType: {"album", "Soundtrack"}}},
		{"soundtrack in one text", "Hans", lastFM{artist: []string{"Rock"}}, "", []string{"Hans - Fog"}, model.Tags{model.TagReleaseType: {"album; soundtrack"}}},
		{"soundtrack", "soundtrack", lastFM{artist: []string{"Rock"}}, "", []string{"soundtrack - Fog"}, nil},
		{"down", "Ann", lastFM{err: errors.New("down")}, "", []string{"Ann - Fog"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folders := testkit.Folders(t)
			genreTrack(t, folders[model.RootInbox], "1", tt.albumArtist, "", tt.tags)
			a := loudApp(t, folders, nil, plan.TagRules{})
			a.prep.UseGenres(&tt.service)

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
	a.prep.Remember(repos.NewAnswers(a.db), time.Hour, time.Hour)
	service := &lastFM{album: []string{"Rock"}}
	a.prep.UseGenres(service)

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
	service := &lastFM{album: []string{"Rock"}}
	a.prep.UseGenres(service)

	importAlbum(t, a)
	if got := genresBelow(t, folders[model.RootLibrary]); !slices.Equal(got, []string{"1:"}) {
		t.Errorf("genres %q", got)
	}
	if len(service.asked) != 0 {
		t.Errorf("asked %q for nothing", service.asked)
	}
}

// A path rule may name the genre: the folder follows the one Last.fm told.
func TestGenresPath(t *testing.T) {
	folders := testkit.Folders(t)
	genreTrack(t, folders[model.RootInbox], "1", "Ann", "")
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.set.Paths.Rules = []settings.PathRule{{Path: "%if{$genre,$genre,NONE}/$album/$title"}}
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.newInbox(folders, nil, nil, repos.NewMatches(a.db), rules)
	a.prep.UseGenres(&lastFM{album: []string{"Rock"}})

	planned, err := a.inbox.Preview(context.Background(), "new album", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if planned.Change.Folder != "Rock/Fog" {
		t.Errorf("folder %q", planned.Change.Folder)
	}
}

// TagLib reads several genres of a WMA file back in another order, which
// refused the import: it gets one.
func TestGenresWMA(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "new album", "1.wma"),
		model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"1"}, "TRACKNUMBER": {"1"}})
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.prep.UseGenres(&lastFM{album: []string{"Rock", "Pop"}})

	importAlbum(t, a)
	for name, tags := range tagsBelow(t, folders[model.RootLibrary], ".wma") {
		if !slices.Equal(tags[model.TagGenre], []string{"Rock"}) {
			t.Errorf("%s: %q", name, tags[model.TagGenre])
		}
	}
}

// A cancel stops the preview.
func TestGenresCancelled(t *testing.T) {
	folders := testkit.Folders(t)
	genreTrack(t, folders[model.RootInbox], "1", "Ann", "")
	a := loudApp(t, folders, nil, plan.TagRules{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.prep.UseGenres(&lastFM{cancel: cancel})

	if _, err := a.inbox.Preview(ctx, "new album", "", model.OriginOwner); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
}

// The owner's genre rules apply to what an import writes, from the file's own
// tags as from Last.fm; a track that has none left gets some.
func TestImportGenreRules(t *testing.T) {
	folders := testkit.Folders(t)
	inbox := folders[model.RootInbox]
	genreTrack(t, inbox, "1", "Ann", "")
	genreTrack(t, inbox, "2", "Ann", "pop-rock")
	genreTrack(t, inbox, "3", "Ann", "Seen Live")
	rules, err := plan.NewTagRules(settings.Tags{Genres: settings.Genres{
		Map:  map[string]settings.GenreList{"Pop Rock": {"Rock"}},
		Drop: []string{"seen live"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a := loudApp(t, folders, nil, rules)
	a.prep.UseGenres(&lastFM{album: []string{"Seen Live", "Pop Rock", "Rock", "Folk"}})

	importAlbum(t, a)
	want := []string{"1:Rock;Folk", "2:Rock", "3:Rock;Folk"}
	if got := genresBelow(t, folders[model.RootLibrary]); !slices.Equal(got, want) {
		t.Errorf("genres %q, want %q", got, want)
	}
}
