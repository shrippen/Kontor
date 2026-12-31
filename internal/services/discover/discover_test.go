package discover

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

// giveUp is after how many failures in a row rounds leaves a source.
const giveUp = 3

func id(n int) string    { return fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", n) }
func group(n int) string { return fmt.Sprintf("bbbbbbbb-0000-0000-0000-%012d", n) }

// fake is a source, the catalogue and the player; it notes what it was asked.
type fake struct {
	similar []model.Artist
	err     error
	asked   []string
	groups  []model.ReleaseGroup
	listErr error
	listed  []string
	played  []model.Played
	deaf    error
	cancel  context.CancelFunc
	answers int // asks answered before err and listErr
}

func (f *fake) Similar(_ context.Context, a model.Artist) ([]model.Artist, error) {
	f.asked = append(f.asked, a.Name)
	if f.cancel != nil {
		f.cancel()
	}
	if f.err != nil && len(f.asked) > f.answers {
		return nil, f.err
	}
	return slices.Clone(f.similar), nil
}

func (f *fake) Discography(_ context.Context, artist string) ([]model.ReleaseGroup, error) {
	f.listed = append(f.listed, artist)
	if len(f.listed) > f.answers {
		return f.groups, f.listErr
	}
	return f.groups, nil
}

func (f *fake) Plays(context.Context) ([]model.Played, error) { return f.played, f.deaf }

type world struct {
	*Service
	store   *repos.Discover
	watched *repos.Watched
	albums  *repos.Albums
}

// collection has one album of each of n artists, "Artist 1" to "Artist n".
func collection(t *testing.T, n int, player Player, f *fake, sources ...Named) world {
	t.Helper()
	d := testkit.Database(t)
	w := world{store: repos.NewDiscover(d), watched: repos.NewWatched(d), albums: repos.NewAlbums(d)}
	var entries []model.Entry
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("Artist %03d", i)
		entries = append(entries, model.Entry{Album: model.Album{Folder: name + "/One", Artist: name, Title: "One", Tracks: 1},
			Tracks: []model.TrackRow{{Name: "01.flac", Tags: model.Tags{model.TagAlbumArtistID: {id(i)}, model.TagReleaseGroupID: {group(i)}}}}})
	}
	if err := w.albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	w.Service = New(Parts{Store: w.store, Watched: w.watched, Albums: w.albums, Sources: sources, Catalogue: f, Player: player, Queue: jobs.New()})
	return w
}

func (w world) run(t *testing.T, now time.Time) Overview {
	t.Helper()
	if err := w.Run(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	out, err := w.Overview()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func names(found []model.Similar) (out []string) {
	for _, f := range found {
		out = append(out, f.Artist.Name)
	}
	return out
}

var day = time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)

func TestRun(t *testing.T) {
	f := &fake{similar: []model.Artist{{ID: id(100), Name: "Fog"}, {Name: "artist 002"}, {ID: "nonsense", Name: "Sea"}},
		groups: []model.ReleaseGroup{{ID: group(50), Title: "Lost", Type: "Album", FirstDate: "2001"}, {ID: group(1), Title: "One", Type: "Album", FirstDate: "2000"}}}
	w := collection(t, 2, nil, f, Named{model.ServiceDeezer, f})
	got := w.run(t, day)

	if !got.Ran || !slices.Equal(names(got.Artists), []string{"Fog", "Sea"}) || got.Artists[1].Artist.ID != "" || len(got.Troubles) != 0 {
		t.Errorf("%+v", got)
	}
	// Both artists got the same list: the owned album is not on it, the other
	// only once.
	if len(got.Albums) != 1 || got.Albums[0].Group.Title != "Lost" {
		t.Errorf("%+v", got.Albums)
	}
}

// Answers are kept for weeks; the longest unasked come first, at most perRun.
func TestRunRenews(t *testing.T) {
	f := &fake{}
	w := collection(t, perRun+5, nil, f, Named{model.ServiceDeezer, f})
	for _, c := range []struct {
		name  string
		at    time.Time
		asked int
	}{{"first", day, perRun}, {"rest", day.Add(time.Hour), 5}, {"fresh", day.Add(48 * time.Hour), 0}, {"weeks", day.Add(renewAfter + 2*time.Hour), perRun}} {
		f.asked, f.listed = nil, nil
		w.run(t, c.at)
		if len(f.asked) != c.asked {
			t.Errorf("%s: %d similar asked, want %d", c.name, len(f.asked), c.asked)
		}
	}
}

// A source that fails keeps its old answers, is given up after three in a
// row, and the next run goes on with others first.
func TestRunFails(t *testing.T) {
	f := &fake{similar: []model.Artist{{Name: "Fog"}}}
	w := collection(t, 6, nil, f, Named{model.ServiceDeezer, f})
	w.run(t, day)

	later := day.Add(renewAfter)
	f.err, f.listErr, f.asked, f.listed = errors.New("gone"), errors.New("gone"), nil, nil
	got := w.run(t, later)
	if len(f.asked) != giveUp || len(f.listed) != giveUp || !slices.Equal(names(got.Artists), []string{"Fog"}) {
		t.Errorf("%q %q %v", f.asked, f.listed, names(got.Artists))
	}
	if want := []Trouble{{model.ServiceDeezer, model.TroubleAnswer}, {model.ServiceMusicBrainz, model.TroubleAnswer}}; !slices.Equal(got.Troubles, want) {
		t.Error(got.Troubles)
	}

	first := slices.Clone(f.asked)
	f.asked = nil
	w.run(t, later.Add(2*retryAfter))
	if len(f.asked) != giveUp || slices.Contains(first, f.asked[0]) {
		t.Errorf("after %q came %q", first, f.asked)
	}

	f.err, f.listErr = nil, nil
	if got = w.run(t, later.Add(4*retryAfter)); len(got.Troubles) != 0 {
		t.Error(got.Troubles)
	}
}

// A refused key ends one source at once; the others go on.
func TestRunKey(t *testing.T) {
	refused := &fake{err: fmt.Errorf("x: %w", model.ErrKeyRefused)}
	f := &fake{similar: []model.Artist{{Name: "Fog"}}, listErr: musicbrainz.ErrCut}
	w := collection(t, 5, nil, f, Named{model.ServiceLastfm, refused}, Named{model.ServiceDeezer, f})
	got := w.run(t, day)
	if len(refused.asked) != 1 || len(f.asked) != 5 || len(got.Artists) != 1 {
		t.Error(refused.asked, f.asked, got.Artists)
	}
	if want := []Trouble{{model.ServiceLastfm, model.TroubleKey}}; !slices.Equal(got.Troubles, want) {
		t.Error(got.Troubles)
	}
}

func TestRunCancelled(t *testing.T) {
	f := &fake{similar: []model.Artist{{Name: "Fog"}}}
	w := collection(t, 3, nil, f, Named{model.ServiceDeezer, f})
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	if err := w.Run(ctx, day); !errors.Is(err, context.Canceled) || len(f.asked) != 1 {
		t.Fatal(err, f.asked)
	}
	if kept, err := w.store.Similar(); err != nil || len(kept) != 0 {
		t.Error("half stored:", kept, err)
	}
}

// Plays weigh the artists; without an answer the last numbers stay.
func TestRunPlays(t *testing.T) {
	f := &fake{played: []model.Played{{Artist: "ARTIST 003", Plays: 40}, {Artist: "Artist 002", Plays: 2}, {Artist: "artist 002", Plays: 3}}}
	w := collection(t, 3, f, f, Named{model.ServiceDeezer, f})
	w.run(t, day)
	if want := []string{"Artist 003", "Artist 002", "Artist 001"}; !slices.Equal(f.asked, want) {
		t.Error(f.asked)
	}

	f.deaf, f.played = errors.New("down"), nil
	got := w.run(t, day.Add(time.Hour))
	plays, err := w.store.Plays()
	if err != nil || plays[wrkit.TitleKey("Artist 002")] != 5 {
		t.Error(plays, err)
	}
	if want := []Trouble{{model.ServiceNavidrome, model.TroubleAnswer}}; !slices.Equal(got.Troubles, want) {
		t.Error(got.Troubles)
	}
}

// What is watched, hidden or came in is gone at once, and comes back.
func TestHide(t *testing.T) {
	f := &fake{similar: []model.Artist{{ID: id(100), Name: "Fog"}, {Name: "Sea"}, {ID: id(101), Name: "Sky"}},
		groups: []model.ReleaseGroup{{ID: group(50), Title: "Lost", Type: "Album", FirstDate: "2001"}}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	w.run(t, day)

	hidden := []model.Hidden{{Kind: model.HiddenArtist, Name: "Sea"}, {Kind: model.HiddenAlbum, ID: group(50), Name: "Lost"}}
	for _, h := range hidden {
		if err := w.Hide(h); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.watched.Add(model.Watched{ID: id(101), Name: "Sky", Kind: model.WatchArtist}); err != nil {
		t.Fatal(err)
	}
	got := w.run(t, day.Add(time.Hour))
	if !slices.Equal(names(got.Artists), []string{"Fog"}) || len(got.Albums) != 0 || len(got.Hidden) != 2 {
		t.Errorf("%+v", got)
	}

	for _, h := range hidden {
		if err := w.Show(h); err != nil {
			t.Fatal(err)
		}
	}
	got = w.run(t, day.Add(2*time.Hour))
	if !slices.Contains(names(got.Artists), "Sea") || len(got.Albums) != 1 {
		t.Errorf("%+v", got)
	}
	for _, bad := range []model.Hidden{{Kind: model.HiddenAlbum}, {Kind: model.HiddenArtist}, {Kind: "x", ID: id(1)}} {
		if err := w.Hide(bad); !errors.Is(err, ErrSuggestion) {
			t.Error(bad, err)
		}
	}
}

// One artist does not fill the page.
func TestAlbumsPerArtist(t *testing.T) {
	var groups []model.ReleaseGroup
	for i := range perArtist + 2 {
		groups = append(groups, model.ReleaseGroup{ID: group(100 + i), Title: fmt.Sprintf("T%d", i), Type: "Album", FirstDate: "2001"})
	}
	f := &fake{groups: groups}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	got := w.run(t, day)
	if len(got.Albums) != perArtist || got.Albums[perArtist-1].Rest != 2 || got.Fewer != 2 {
		t.Errorf("%+v %d", got.Albums, got.Fewer)
	}
}

// Switched off, nothing is asked or queued.
func TestOff(t *testing.T) {
	f := &fake{}
	w := collection(t, 1, nil, f)
	got, err := w.Overview()
	if err != nil || got.On || w.Ask() != nil || len(w.parts.Queue.List()) != 0 {
		t.Error(got, err)
	}
}

// own adds an album with these tags and no release group.
func (w world) own(t *testing.T, folder, artist, title string, tags model.Tags) {
	t.Helper()
	err := w.albums.Put([]model.Entry{{Album: model.Album{Folder: folder, Artist: artist, Title: title, Tracks: 1},
		Tracks: []model.TrackRow{{Name: "01.flac", Tags: tags}}}})
	if err != nil {
		t.Fatal(err)
	}
}

func albums(found []Album) (out []string) {
	for _, a := range found {
		out = append(out, a.Group.Title)
	}
	return out
}

func studio(n int, title string) model.ReleaseGroup {
	return model.ReleaseGroup{ID: group(n), Title: title, Type: "Album", FirstDate: "2001"}
}

// Without a release group an album is owned by its title, also with what
// stands in brackets; with one only the group counts.
func TestAlbumsOwned(t *testing.T) {
	f := &fake{groups: []model.ReleaseGroup{studio(50, "Abbey Road"), studio(51, "One")}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	w.own(t, "Artist 001/Road", "Artist 001", "Abbey Road (Remastered)", model.Tags{model.TagAlbumArtistID: {id(1)}})
	// "One" of the collection has group(1), so group(51) of the same name is another.
	if got := albums(w.run(t, day).Albums); !slices.Equal(got, []string{"One"}) {
		t.Errorf("%q", got)
	}
}

// Who shares an album is in the collection, each by name and ID.
func TestSharedAlbumArtists(t *testing.T) {
	f := &fake{similar: []model.Artist{{ID: id(100), Name: "Ann"}, {Name: "Bo"}, {Name: "Ann & Bo"}, {Name: "Cy"}, {ID: id(101), Name: "Else"}}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	w.run(t, day)
	// Read after the run: the page must know without another.
	w.own(t, "Ann & Bo/Two", "Ann & Bo", "Two", model.Tags{model.TagAlbumArtist: {"Ann & Bo"},
		"ALBUMARTISTS": {"Ann", "Bo"}, model.TagAlbumArtistID: {id(100), id(101)}})
	got, err := w.Overview()
	if err != nil || !slices.Equal(names(got.Artists), []string{"Cy"}) {
		t.Errorf("%q %v", names(got.Artists), err)
	}
}

// What is shown again is there at once, also if a run passed meanwhile.
func TestShowAtOnce(t *testing.T) {
	f := &fake{similar: []model.Artist{{Name: "Fog"}}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	sea := model.Hidden{Kind: model.HiddenArtist, Name: "Fog"}
	if err := w.Hide(sea); err != nil {
		t.Fatal(err)
	}
	if got := w.run(t, day); len(got.Artists) != 0 {
		t.Fatal(names(got.Artists))
	}
	if err := w.Show(sea); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Overview(); err != nil || !slices.Equal(names(got.Artists), []string{"Fog"}) {
		t.Errorf("%q %v", names(got.Artists), err)
	}
}

// Without Navidrome nothing is said of it.
func TestNavidromeGone(t *testing.T) {
	f := &fake{deaf: errors.New("down")}
	w := collection(t, 1, f, f, Named{model.ServiceDeezer, f})
	w.run(t, day)
	w.parts.Player = nil
	if got, err := w.Overview(); err != nil || len(got.Troubles) != 0 {
		t.Error(got.Troubles, err)
	}
}

func TestCatalogueFails(t *testing.T) {
	f := &fake{listErr: errors.New("gone")}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	if got := w.run(t, day); !slices.Equal(got.Troubles, []Trouble{{model.ServiceMusicBrainz, model.TroubleAnswer}}) {
		t.Error(got.Troubles)
	}
	f.listErr = nil
	if got := w.run(t, day.Add(2*retryAfter)); len(got.Troubles) != 0 {
		t.Error(got.Troubles)
	}
}

// "n more" counts what the page left out, also where it filled up.
func TestAlbumsPageFull(t *testing.T) {
	const artists = shown/perArtist + 1
	f := &fake{}
	w := collection(t, artists, nil, f, Named{model.ServiceDeezer, f})
	n := 0
	for i := 1; i <= artists; i++ {
		lacks := perArtist + 2
		if i == 1 {
			lacks = perArtist - 1
		}
		var groups []model.ReleaseGroup
		for range lacks {
			n++
			groups = append(groups, studio(1000+n, fmt.Sprintf("T%03d", n)))
		}
		if err := w.watched.SetGroups(id(i), groups, model.ListWhole, day); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Overview()
	if err != nil {
		t.Fatal(err)
	}
	listed, rest := map[string]int{}, map[string]int{}
	for _, a := range got.Albums {
		listed[a.ArtistID]++
		rest[a.ArtistID] += a.Rest
	}
	cut := id(shown/perArtist + 1)
	if len(got.Albums) != shown || listed[cut] == 0 || listed[cut] == perArtist || listed[cut]+rest[cut] != perArtist+2 {
		t.Errorf("%d listed, of the last %d and %d more", len(got.Albums), listed[cut], rest[cut])
	}
}

// A label of the same name hides no artist.
func TestWatchedLabel(t *testing.T) {
	f := &fake{similar: []model.Artist{{ID: id(100), Name: "Fog"}}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	if err := w.watched.Add(model.Watched{ID: id(200), Name: "Fog", Kind: model.WatchLabel}); err != nil {
		t.Fatal(err)
	}
	if got := w.run(t, day); !slices.Equal(names(got.Artists), []string{"Fog"}) {
		t.Errorf("%q", names(got.Artists))
	}
}

// A shared album without a release group is owned under each of its artists.
func TestSharedAlbumOwned(t *testing.T) {
	f := &fake{groups: []model.ReleaseGroup{studio(60, "Two")}}
	w := collection(t, 2, nil, f, Named{model.ServiceDeezer, f})
	w.own(t, "Shared/Two", "Artist 001 & Artist 002", "Two", model.Tags{model.TagAlbumArtistID: {id(1), id(2)}})
	if got := albums(w.run(t, day).Albums); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

// An album may name its artists by ID alone; the tracks tell the names.
func TestSharedAlbumByTracks(t *testing.T) {
	f := &fake{similar: []model.Artist{{Name: "Ann"}, {Name: "Bo"}, {Name: "Guest"}}}
	w := collection(t, 1, nil, f, Named{model.ServiceDeezer, f})
	w.own(t, "Ann & Bo/Two", "Ann & Bo", "Two", model.Tags{model.TagAlbumArtist: {"Ann & Bo"},
		model.TagAlbumArtistID: {id(100), id(101)},
		model.TagArtists:       {"Ann", "Guest", "Bo"}, model.TagArtistID: {id(100), id(102), id(101)}})
	if got := names(w.run(t, day).Artists); !slices.Equal(got, []string{"Guest"}) {
		t.Errorf("%q", got)
	}
}

// A run given up on a source keeps the warning, also after an answer.
func TestRunGivenUp(t *testing.T) {
	f := &fake{err: errors.New("gone"), listErr: errors.New("gone"), answers: 1}
	w := collection(t, 1+giveUp, nil, f, Named{model.ServiceDeezer, f})
	want := []Trouble{{model.ServiceDeezer, model.TroubleAnswer}, {model.ServiceMusicBrainz, model.TroubleAnswer}}
	if got := w.run(t, day).Troubles; !slices.Equal(got, want) {
		t.Error(got)
	}
}

// Without any ID the single names of a shared album tell whose it is.
func TestSharedAlbumNamesOnly(t *testing.T) {
	f := &fake{groups: []model.ReleaseGroup{studio(60, "Two")}}
	w := collection(t, 2, nil, f, Named{model.ServiceDeezer, f})
	w.own(t, "Shared/Two", "Artist 001 & Artist 002", "Two", model.Tags{model.TagAlbumArtists: {"Artist 001", "Artist 002"}})
	if got := albums(w.run(t, day).Albums); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

// A source that asks for a paid account says so, not that the key is wrong.
func TestRunPro(t *testing.T) {
	refused := &fake{err: fmt.Errorf("x: %w", model.ErrProRequired)}
	w := collection(t, 2, nil, &fake{}, Named{model.ServiceLastfm, refused})
	got := w.run(t, day)
	if want := []Trouble{{model.ServiceLastfm, model.TroublePro}}; !slices.Equal(got.Troubles, want) {
		t.Error(got.Troubles)
	}
}

// Both searches of a night read once; a failed read is tried again.
func TestReadPlaysOnce(t *testing.T) {
	f := &fake{played: []model.Played{{Artist: "Ann", Plays: 1}}}
	w := collection(t, 1, f, f)
	for _, c := range []struct {
		after time.Duration
		deaf  bool
		plays int // as kept afterwards
	}{
		{0, true, 0},
		{time.Minute, false, 2},
		{2 * time.Minute, false, 2},
		{2 * playsFresh, false, 4},
	} {
		f.deaf = nil
		if c.deaf {
			f.deaf = errors.New("down")
		}
		if err := w.ReadPlays(context.Background(), day.Add(c.after)); err != nil {
			t.Fatal(err)
		}
		plays, err := w.store.Plays()
		if err != nil || plays[wrkit.TitleKey("Ann")] != c.plays {
			t.Error(c.after, plays, err)
		}
		f.played[0].Plays++
	}
}

// The search for concerts reads the plays too. That is no search for
// suggestions, so the page still says there was none.
func TestPlaysAreNoRun(t *testing.T) {
	f := &fake{played: []model.Played{{Artist: "Ann", Plays: 1}}}
	w := collection(t, 1, f, f, Named{Name: model.ServiceDeezer, Source: f})
	for _, f.deaf = range []error{errors.New("down"), nil} {
		if err := w.ReadPlays(context.Background(), day); err != nil {
			t.Fatal(err)
		}
		if got, err := w.Overview(); err != nil || !got.On || got.Ran {
			t.Errorf("plays read, Navidrome %v: ran %v, %v", f.deaf, got.Ran, err)
		}
	}
}
