package concerts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

func id(n int) string    { return fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", n) }
func place(n int) string { return fmt.Sprintf("cccccccc-0000-0000-0000-%012d", n) }

var start = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)

// events is MusicBrainz and tickets Ticketmaster; both note what they were asked.
type events struct {
	found  []model.Concert
	places []model.Venue
	err    error
	lost   error // of the search for places
	asked  [][]string
	placed [][]string
}

func (e *events) Events(_ context.Context, ids []string, _ time.Time) ([]model.Concert, error) {
	e.asked = append(e.asked, slices.Clone(ids))
	return slices.DeleteFunc(slices.Clone(e.found), func(c model.Concert) bool { return !slices.Contains(ids, c.Artist) }), e.err
}

func (e *events) Places(_ context.Context, ids []string) ([]model.Venue, error) {
	e.placed = append(e.placed, ids)
	return e.places, e.lost
}

type tickets struct {
	found    []model.Concert
	err      error
	broken   []string // names whose search always fails
	searched []string
	listed   []string
}

func (t *tickets) Attraction(_ context.Context, a model.Artist) (string, error) {
	t.searched = append(t.searched, a.Name)
	if slices.Contains(t.broken, a.Name) {
		return "", errors.New("broken")
	}
	if a.Name == "Stranger" {
		return "", t.err
	}
	return "A-" + a.Name, t.err
}

func (t *tickets) Events(_ context.Context, attraction string) ([]model.Concert, error) {
	t.listed = append(t.listed, attraction)
	return slices.Clone(t.found), t.err
}

type world struct {
	*Service
	store   *repos.Concerts
	watched *repos.Watched
	mb      *events
	tm      *tickets
}

// collection has one album each of the artists "Artist 1" to "Artist n", of
// whom the first "heard" were played, the earlier the more.
func collection(t *testing.T, n, heard int) world {
	t.Helper()
	d := testkit.Database(t)
	albums, plays := repos.NewAlbums(d), repos.NewDiscover(d)
	var entries []model.Entry
	played := map[string]int{}
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("Artist %d", i)
		if i <= heard {
			played[fmt.Sprintf("artist%d", i)] = 1000 - i
		}
		entries = append(entries, model.Entry{Album: model.Album{Folder: name + "/One", Artist: name, Title: "One", Tracks: 1},
			Tracks: []model.TrackRow{{Name: "01.flac", Tags: model.Tags{model.TagAlbumArtistID: {id(i)}}}}})
	}
	if err := errors.Join(albums.Put(entries), plays.SetPlays(played)); err != nil {
		t.Fatal(err)
	}

	lat, lon := 10.0, 10.0
	w := world{store: repos.NewConcerts(d), watched: repos.NewWatched(d), mb: &events{}, tm: &tickets{}}
	w.Service = New(Parts{Store: w.store, Watched: w.watched, Plays: plays, ReadPlays: func(context.Context, time.Time) error { return nil }, Albums: albums, MusicBrainz: w.mb, Tickets: w.tm,
		Where: &settings.Concerts{Latitude: &lat, Longitude: &lon}, Queue: jobs.New()})
	return w
}

func (w world) run(t *testing.T, at time.Time) {
	t.Helper()
	if err := w.Run(context.Background(), at); err != nil {
		t.Fatal(err)
	}
}

func (w world) watch(t *testing.T, artist, name string, kind model.WatchKind) {
	t.Helper()
	if err := w.watched.Add(model.Watched{ID: artist, Name: name, Kind: kind}); err != nil {
		t.Fatal(err)
	}
}

func (w world) see(t *testing.T, at time.Time) Overview {
	t.Helper()
	out, err := w.overviewAt(at)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func listed(o Overview) (out []string) {
	for _, c := range o.Concerts {
		out = append(out, fmt.Sprintf("%s %s %v %v", c.ID, c.Name, c.Watched, c.Heard))
	}
	return out
}

func near() *model.Point { return &model.Point{Lat: 10.1, Lon: 10} }

// The watched artists and the most heard are asked about, no others.
func TestWhom(t *testing.T) {
	w := collection(t, 70, 60)
	w.watch(t, id(70), "Artist 70", model.WatchArtist)
	w.watch(t, id(1), "Artist 1", model.WatchArtist)
	w.watch(t, id(99), "A Label", model.WatchLabel)
	w.run(t, start)

	var asked []string
	for _, bundle := range w.mb.asked {
		if len(bundle) > bundled {
			t.Error("bundle of", len(bundle))
		}
		asked = append(asked, bundle...)
	}
	want := []string{id(70)}
	for i := 1; i <= mostHeard; i++ {
		want = append(want, id(i))
	}
	slices.Sort(asked)
	slices.Sort(want)
	if !slices.Equal(asked, want) || len(w.tm.searched) != len(want) {
		t.Error(len(asked), len(w.tm.searched), len(want))
	}
}

// Both sources are shown, places are looked up once and kept.
func TestRunShows(t *testing.T) {
	w := collection(t, 2, 1)
	w.watch(t, id(2), "Artist 2", model.WatchArtist)
	w.mb.found = []model.Concert{{Source: model.ServiceMusicBrainz, ID: "m", Artist: id(2), Date: "2027-02-01",
		Venue: model.Venue{ID: place(1), Name: "Nebelhalle"}, URL: "https://example.org/m"},
		{Source: model.ServiceMusicBrainz, ID: "n", Artist: id(2), Date: "2027-02-03", Venue: model.Venue{ID: place(2), Name: "Nowhere"}}}
	w.mb.places = []model.Venue{{ID: place(1), Name: "Nebelhalle", City: "Musterstadt", At: near()}}
	w.tm.found = []model.Concert{{Source: model.ServiceTicketmaster, ID: "t", Date: "2027-03-01", Venue: model.Venue{Name: "Keller", At: near()}},
		{Source: model.ServiceTicketmaster, ID: "old", Date: "2026-03-01", Venue: model.Venue{Name: "Keller", At: near()}}}
	w.run(t, start)

	got := w.see(t, start)
	want := []string{"m Artist 2 true false", "t Artist 1 false true", "t Artist 2 true false"}
	if !slices.Equal(listed(got), want) || got.Unplaced != 1 || !got.Ran || !got.Asked.Equal(start) || got.Artists != 2 || len(got.Troubles) != 0 {
		t.Errorf("%q %+v", listed(got), got)
	}
	if got.Concerts[0].Venue.City != "Musterstadt" || len(w.mb.placed) != 1 {
		t.Error(got.Concerts[0].Venue, w.mb.placed)
	}

	// A day later nothing is due; a week later all is, but not the places.
	w.run(t, start.Add(24*time.Hour))
	if len(w.mb.asked) != 1 || len(w.tm.searched) != 2 {
		t.Error("asked again:", w.mb.asked, w.tm.searched)
	}
	w.run(t, start.Add(renewAfter))
	if len(w.mb.asked) != 2 || len(w.tm.searched) != 4 || len(w.mb.placed) != 1 {
		t.Error("not asked again:", w.mb.asked, w.tm.searched, w.mb.placed)
	}
}

// An artist Ticketmaster does not know is remembered so for a while.
func TestNoAttraction(t *testing.T) {
	w := collection(t, 0, 0)
	w.watch(t, id(1), "Stranger", model.WatchArtist)
	w.run(t, start)
	w.run(t, start.Add(time.Hour))
	if len(w.tm.searched) != 1 || len(w.tm.listed) != 0 {
		t.Error(w.tm.searched, w.tm.listed)
	}
}

// giveUp is after how many failures in a row rounds leaves a source.
const giveUp = 3

// A source that fails leaves what it said before, and is asked again soon.
func TestSourceFails(t *testing.T) {
	for _, c := range []struct {
		err  error
		want model.SourceTrouble
	}{{errors.New("gone"), model.TroubleAnswer}, {model.ErrTooMany, model.TroubleBusy}, {model.ErrKeyRefused, model.TroubleKey}} {
		w := collection(t, 5, 5)
		w.tm.found = []model.Concert{{Source: model.ServiceTicketmaster, ID: "t", Date: "2027-03-01", Venue: model.Venue{At: near()}}}
		w.run(t, start)
		w.tm.err, w.tm.searched = c.err, nil
		w.tm.listed = nil
		later := start.Add(renewAfter)
		w.run(t, later)

		got := w.see(t, later)
		if len(got.Concerts) != 5 || !slices.Equal(got.Troubles, []Trouble{{model.ServiceTicketmaster, c.want}}) {
			t.Errorf("%v: %d %v", c.err, len(got.Concerts), got.Troubles)
		}
		// A limit or a refused key ends it at once, else after a few in a row.
		want := 1
		if c.want == model.TroubleAnswer {
			want = giveUp
		}
		if asked := max(len(w.tm.searched), len(w.tm.listed)); asked != want {
			t.Error(c.err, "asked", asked, "times")
		}
		w.tm.err = nil
		w.run(t, later.Add(retryAfter))
		if got := w.see(t, later.Add(retryAfter)); len(got.Troubles) != 0 {
			t.Error("still:", got.Troubles)
		}
	}
}

func TestEventsFail(t *testing.T) {
	w := collection(t, 70, 0)
	for i := 1; i <= 70; i++ {
		w.watch(t, id(i), fmt.Sprintf("Artist %d", i), model.WatchArtist)
	}
	w.mb.err = errors.New("busy")
	w.run(t, start)
	got := w.see(t, start)
	if len(w.mb.asked) != giveUp || !slices.Equal(got.Troubles, []Trouble{{model.ServiceMusicBrainz, model.TroubleAnswer}}) {
		t.Error(len(w.mb.asked), got.Troubles)
	}
}

// Two weeks without an answer and Ticketmaster's rows are gone, run or no run.
func TestExpiry(t *testing.T) {
	w := collection(t, 1, 1)
	w.tm.found = []model.Concert{{Source: model.ServiceTicketmaster, ID: "t", Date: "2027-06-01", Venue: model.Venue{At: near()}}}
	w.mb.found = []model.Concert{{Source: model.ServiceMusicBrainz, ID: "m", Artist: id(1), Date: "2027-07-01", Venue: model.Venue{ID: place(1)}}}
	w.mb.places = []model.Venue{{ID: place(1), At: near()}}
	w.run(t, start)

	later := start.Add(keepFor + time.Second)
	if got := listed(w.see(t, later)); !slices.Equal(got, []string{"m Artist 1 false true"}) {
		t.Error("shown:", got)
	}
	if err := w.Expire(later); err != nil {
		t.Fatal(err)
	}
	all, err := w.store.All(time.Time{})
	if err != nil || len(all) != 1 || all[0].ID != "m" {
		t.Error("kept:", all, err)
	}
}

// Without a place nothing is asked; without a key only MusicBrainz is.
func TestSwitchedOff(t *testing.T) {
	w := collection(t, 1, 1)
	w.parts.Where = nil
	w.run(t, start)
	if err := w.Ask(); err != nil {
		t.Fatal(err)
	}
	got := w.see(t, start)
	if got.On || w.parts.Queue.Busy(runSearch, "") || len(w.mb.asked)+len(w.tm.searched) != 0 {
		t.Error("asked though off")
	}

	w = collection(t, 1, 1)
	w.parts.Tickets = nil
	w.run(t, start)
	if got := w.see(t, start); got.Tickets || len(w.mb.asked) != 1 || len(w.tm.searched) != 0 {
		t.Error(got.Tickets, w.mb.asked, w.tm.searched)
	}
}

// An artist watched by ID alone has no name to search for.
func TestNameless(t *testing.T) {
	w := collection(t, 0, 0)
	w.watch(t, id(1), id(1), model.WatchArtist)
	w.run(t, start)
	if len(w.tm.searched) != 0 || len(w.mb.asked) != 1 || strings.TrimSpace(w.mb.asked[0][0]) != id(1) {
		t.Error(w.tm.searched, w.mb.asked)
	}
}

// Artists that fail for good do not keep the others from being asked about.
func TestBrokenArtists(t *testing.T) {
	w := collection(t, 5, 5)
	w.tm.broken = []string{"Artist 1", "Artist 2", "Artist 3"}
	w.run(t, start)
	w.run(t, start.Add(24*time.Hour))
	for _, name := range []string{"Artist 4", "Artist 5"} {
		if !slices.Contains(w.tm.searched, name) {
			t.Error("never asked:", name, w.tm.searched)
		}
	}
}

// Without places the concerts are kept, unplaced, and asked again soon.
func TestPlacesFail(t *testing.T) {
	w := collection(t, 1, 1)
	w.mb.found = []model.Concert{{Source: model.ServiceMusicBrainz, ID: "m", Artist: id(1), Date: "2027-07-01", Venue: model.Venue{ID: place(1)}}}
	w.mb.lost = errors.New("gone")
	w.run(t, start)
	got := w.see(t, start)
	if got.Unplaced != 1 || !slices.Equal(got.Troubles, []Trouble{{model.ServiceMusicBrainz, model.TroubleAnswer}}) {
		t.Error(got.Unplaced, got.Troubles)
	}

	w.mb.lost, w.mb.places = nil, []model.Venue{{ID: place(1), At: near()}}
	later := start.Add(retryAfter)
	w.run(t, later)
	if got := w.see(t, later); len(got.Concerts) != 1 || got.Unplaced != 0 || len(got.Troubles) != 0 {
		t.Error(got.Concerts, got.Unplaced, got.Troubles)
	}
}

// A place asked for long ago counts on while MusicBrainz does not answer.
func TestOldPlaceStays(t *testing.T) {
	w := collection(t, 1, 1)
	w.mb.found = []model.Concert{{Source: model.ServiceMusicBrainz, ID: "m", Artist: id(1), Date: "2028-07-01", Venue: model.Venue{ID: place(1)}}}
	w.mb.places = []model.Venue{{ID: place(1), At: near()}}
	w.run(t, start)

	w.mb.lost = errors.New("gone")
	later := start.Add(placesFor + time.Hour)
	w.run(t, later)
	if got := w.see(t, later); len(w.mb.placed) != 2 || len(got.Concerts) != 1 || got.Unplaced != 0 {
		t.Error(w.mb.placed, got.Concerts, got.Unplaced)
	}
}

// Without a name Ticketmaster cannot be asked, so it has not been.
func TestNamelessNotAsked(t *testing.T) {
	w := collection(t, 0, 0)
	w.watch(t, id(1), "", model.WatchArtist)
	w.run(t, start)
	asked, err := w.store.Asked(model.ServiceTicketmaster)
	if err != nil || len(asked) != 0 || len(w.tm.searched) != 0 {
		t.Error(asked, w.tm.searched, err)
	}
}

// One failed ask after answers, here the last, does not put a source in doubt.
func TestLastAskFails(t *testing.T) {
	w := collection(t, 3, 3)
	w.tm.broken = []string{"Artist 3"}
	w.run(t, start)
	if got := w.see(t, start); len(w.tm.searched) != 3 || len(got.Troubles) != 0 {
		t.Error(w.tm.searched, got.Troubles)
	}
}
