package watch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/notify"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// giveUp is after how many failures in a row rounds leaves a source.
const giveUp = 3

const (
	ann = "aaaaaaaa-0000-0000-0000-000000000001"
	bo  = "aaaaaaaa-0000-0000-0000-000000000002"
)

// source answers with these releases by artist; a missing artist fails.
type source struct {
	groups map[string][]model.ReleaseGroup
	err    error  // beside the groups
	during func() // runs while a label is asked for
	first  bool   // the next label is answered whatever err says
	asked  []string
}

func (s *source) Artists(_ context.Context, name string) ([]model.Artist, error) {
	return []model.Artist{{ID: ann, Name: name}}, nil
}

func (s *source) Discography(_ context.Context, id string) ([]model.ReleaseGroup, error) {
	s.asked = append(s.asked, id)
	groups, ok := s.groups[id]
	if !ok {
		return nil, errors.New("gone")
	}
	return groups, s.err
}

func (s *source) Labels(_ context.Context, name string) ([]model.Artist, error) {
	return []model.Artist{{ID: bo, Name: name + " Records"}}, nil
}

func (s *source) LabelReleases(_ context.Context, id, since string) ([]model.ReleaseGroup, error) {
	s.asked = append(s.asked, "label "+id+" "+since)
	if during := s.during; during != nil {
		s.during = nil
		during()
	}
	if s.first {
		s.first = false
		return s.groups[id], nil
	}
	return s.groups[id], s.err
}

func (s *source) Series(_ context.Context, name string) ([]model.Artist, error) {
	return []model.Artist{{ID: bo, Name: name + " Series"}}, nil
}

func (s *source) SeriesGroups(_ context.Context, id string) ([]model.ReleaseGroup, error) {
	s.asked = append(s.asked, "series "+id)
	return s.groups[id], s.err
}

// Name knows only Bo.
func (s *source) Name(_ context.Context, id string) (string, error) {
	if id != bo {
		return "", errors.New("gone")
	}
	return "Bo", nil
}

// outbox keeps the messages; with down it refuses them, with unsure it
// keeps them and fails.
type outbox struct {
	sent   []string
	down   bool
	unsure bool
}

func (o *outbox) Send(_ context.Context, title, text string) error {
	if o.down {
		return errors.New("down")
	}
	o.sent = append(o.sent, title+"\n"+text)
	if o.unsure {
		return fmt.Errorf("slow: %w", notify.ErrUnsure)
	}
	return nil
}

// getter keeps what it was asked to fetch, once it is ready.
type getter struct {
	ready   bool
	resting bool
	down    bool
	queued  []string
	store   *repos.Downloads
}

func (g *getter) Ready() bool { return g.ready }

func (g *getter) Resting() (bool, error) { return g.resting, nil }

func (g *getter) Queue(artist, title string, quality model.Quality) (int64, error) {
	if g.down {
		return 0, errors.New("down")
	}
	g.queued = append(g.queued, artist+" – "+title+" – "+string(quality))
	return g.store.Add(model.Download{Artist: artist, Title: title, Quality: quality, State: model.DownloadWaiting})
}

func (g *getter) Retry(id int64) error {
	g.queued = append(g.queued, fmt.Sprintf("again %d", id))
	return g.store.Restart(id, model.DownloadNote{}, model.DownloadFailed)
}

// end has a download come to an end.
func (g *getter) end(t *testing.T, id int64, state model.DownloadState, at time.Time, why ...model.Flaw) {
	t.Helper()
	if _, err := g.store.Move(id, model.DownloadRunning, model.DownloadWaiting); err != nil {
		t.Fatal(err)
	}
	if err := g.store.Update(model.Download{ID: id, State: state, Ended: at, Note: model.DownloadNote{Reasons: why}}); err != nil {
		t.Fatal(err)
	}
}

type world struct {
	*Service
	getter *getter
	path   string
	source *source
	outbox *outbox
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{path: filepath.Join(t.TempDir(), "kontor.db"), source: &source{groups: map[string][]model.ReleaseGroup{}}, outbox: &outbox{}, getter: &getter{}}
	testkit.NewDatabase(t, w.path)
	w.open(t)
	return w
}

// open is a start of the program on the same database.
func (w *world) open(t *testing.T) {
	t.Helper()
	d, err := db.Open(w.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	w.getter.store = repos.NewDownloads(d)
	w.Service = New(repos.NewWatched(d), repos.NewAlbums(d), w.source, w.outbox, w.getter)
}

func (w *world) pass(t *testing.T, now time.Time) {
	t.Helper()
	if err := w.Pass(context.Background(), now); err != nil {
		t.Fatal(err)
	}
}

func today() string { return time.Now().Format(model.DateFormat) }

func album(id, date string) model.ReleaseGroup {
	return model.ReleaseGroup{ID: "bbbbbbbb-0000-0000-0000-" + fmt.Sprintf("%012s", id), Title: "Title " + id, Type: model.KindAlbum, FirstDate: date}
}

// An artist that fails holds up no other; each is asked once a day; a new
// release is told once, also after a failed send and a restart.
func TestPass(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today()), album("2", "1990")}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: bo, Name: "Bo"}, {ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}

	w.outbox.down = true
	now := time.Now()
	w.pass(t, now)
	if len(w.source.asked) != 2 || len(w.outbox.sent) != 0 {
		t.Fatalf("asked %v, sent %q", w.source.asked, w.outbox.sent)
	}

	// The page says who failed.
	got, err := w.Overview()
	if err != nil || len(got.Watched) != 2 || got.Watched[0].Failed != nil || got.Watched[1].Failed == nil {
		t.Errorf("%+v, %v", got.Watched, err)
	}

	// Sent on the next pass; Bo failed, so he is asked again, but not yet.
	w.outbox.down = false
	w.pass(t, now.Add(time.Hour))
	if len(w.source.asked) != 2 {
		t.Errorf("asked %v", w.source.asked)
	}
	w.pass(t, now.Add(retryAfter))
	want := "Neue Veröffentlichungen\nAnn – Title 1 (Album, " + today() + ")"
	if len(w.outbox.sent) != 1 || w.outbox.sent[0] != want || len(w.source.asked) != 3 || w.source.asked[2] != bo {
		t.Fatalf("asked %v, sent %q", w.source.asked, w.outbox.sent)
	}

	w.open(t)
	w.pass(t, now.Add(25*time.Hour))
	if len(w.outbox.sent) != 1 || len(w.source.asked) != 5 {
		t.Errorf("asked %d times, sent %q", len(w.source.asked), w.outbox.sent)
	}
}

// While nothing answers, a pass gives up early: the messages wait for it.
func TestPassOutage(t *testing.T) {
	w := newWorld(t)
	for i := range giveUp + 3 {
		if err := w.Watch(model.WatchArtist, []model.Artist{{ID: fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	w.Report(model.Hit{Folder: "prepare/Fog", ReleaseID: "one"})
	now := time.Now()
	w.pass(t, now)
	if len(w.source.asked) != giveUp || len(w.outbox.sent) != 1 {
		t.Errorf("asked %d, sent %q", len(w.source.asked), w.outbox.sent)
	}
	w.pass(t, now.Add(time.Hour)) // the others have their turn
	if len(w.source.asked) != giveUp+3 {
		t.Errorf("asked %d", len(w.source.asked))
	}
}

// A message that may have come is not sent again.
func TestUnsureOnce(t *testing.T) {
	w := newWorld(t)
	w.outbox.unsure = true
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today())}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	w.Report(model.Hit{Folder: "prepare/Fog", ReleaseID: "one"})
	for range 3 {
		w.pass(t, time.Now())
	}
	if len(w.outbox.sent) != 2 {
		t.Errorf("sent %q", w.outbox.sent)
	}
}

// Of a discography cut short the start is kept, and the page says so.
func TestCutDiscography(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", "1990")}
	w.source.err = musicbrainz.ErrCut
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	w.pass(t, time.Now())
	page, err := w.Discography(ann)
	if err != nil || page.All != 1 || !errors.Is(page.Failed, musicbrainz.ErrCut) {
		t.Errorf("%+v, %v", page, err)
	}

	w.open(t) // a restart
	if page, err := w.Discography(ann); err != nil || !errors.Is(page.Failed, musicbrainz.ErrCut) {
		t.Errorf("%v, %v", page.Failed, err)
	}
}

// "Nothing new" is only known once every watched artist was asked of late,
// without a failure and in full; else the page says of whom it is not.
func TestLacks(t *testing.T) {
	w := newWorld(t)
	lacks := func(when string, now time.Time, want Lack) {
		t.Helper()
		found, err := w.lacks(now)
		if err != nil || found[ann] != want {
			t.Errorf("%s: %q, %v, want %q", when, found[ann], err, want)
		}
		doubt, err := w.Doubt() // as of today: nothing is late yet
		if err != nil || doubt.Unasked != (want == LackAnswer) || doubt.Lacking != (want == LackFailed || want == LackRest) {
			t.Errorf("%s: %+v, %v", when, doubt, err)
		}
	}
	if doubt, err := w.Doubt(); err != nil || doubt != (Doubt{}) {
		t.Errorf("nobody is watched: %+v, %v", doubt, err)
	}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lacks("never asked", now, LackAnswer)

	w.pass(t, now)
	lacks("failed", now, LackFailed)

	w.source.groups[ann] = []model.ReleaseGroup{album("1", "1990")}
	w.pass(t, now.Add(retryAfter))
	lacks("answered", now, LackNothing)
	lacks("a day later", now.Add(retryAfter+maxAge+beat), LackNothing)
	lacks("off for a week", now.Add(7*maxAge), LackLate)

	w.source.err = musicbrainz.ErrCut
	w.pass(t, now.Add(2*maxAge))
	lacks("cut short", now.Add(2*maxAge), LackRest)
	w.open(t)
	lacks("cut short, after a restart", now.Add(2*maxAge), LackRest)

	got, err := w.Overview()
	if err != nil || got.Unsure != 1 || got.Watched[0].Lack != LackRest {
		t.Errorf("%+v, %v", got, err)
	}
}

// The album that is there comes with the colour of its cover.
func TestDiscographyColor(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", "1990"), album("2", "1991")}
	if err := w.albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/One", Artist: "Ann"}, Cover: &model.Cover{Color: "#336699", Thumb: []byte{1}},
		Tracks: []model.TrackRow{{Name: "1.flac", Tags: model.Tags{model.TagAlbumArtistID: {ann}, model.TagReleaseGroupID: {album("1", "").ID}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.releases(t.Context(), ann, time.Now()); err != nil {
		t.Fatal(err)
	}
	page, err := w.Discography(ann)
	if err != nil || len(page.Sections) != 1 {
		t.Fatalf("%+v, %v", page, err)
	}
	for _, work := range page.Sections[0].Works {
		if want := map[string]string{"Ann/One": "#336699"}[work.Folder]; work.Color != want {
			t.Errorf("%q has the colour %q, want %q", work.Folder, work.Color, want)
		}
	}
}

// Who is watched anew is asked soon, whatever failed before.
func TestWatchAfterFailure(t *testing.T) {
	w := newWorld(t)
	for range 2 {
		if err := w.Watch(model.WatchArtist, []model.Artist{{ID: bo, Name: "Bo"}}); err != nil {
			t.Fatal(err)
		}
		w.pass(t, time.Now())
		if err := w.Unwatch(bo); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.source.asked) != 2 {
		t.Errorf("asked %v", w.source.asked)
	}
}

// likes is a Navidrome with favourites, or one that is down.
type likes struct {
	artists []model.Artist
	err     error
	asked   atomic.Int32
}

func (l *likes) Favourites(context.Context) ([]model.Artist, error) {
	l.asked.Add(1)
	return l.artists, l.err
}

// The favourites are read at the start and on the beat, not with each pass
// the owner starts; the page says why there are none.
func TestLikesOnBeat(t *testing.T) {
	w := newWorld(t)
	from := &likes{err: errors.New("down")}
	w.UseFavourites(from)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()

	for range 3 {
		w.poke()
		time.Sleep(20 * time.Millisecond)
	}
	if n := from.asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if got, err := w.Overview(); err != nil || !got.Favourites || got.Unread == nil {
		t.Errorf("%+v %v", got, err)
	}
}

// Favourites come first, whatever their number of albums; one without an ID
// gets that of the library, unless two artists share the name. An outage
// keeps the last ones.
func TestSuggestLiked(t *testing.T) {
	id := func(i int) string { return fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", i) }
	credits := []model.Credit{{Artist: "Bo", ArtistID: id(2)}, {Artist: "Twin", ArtistID: id(3)}, {Artist: "Twin", ArtistID: id(4)}}
	for range suggestFrom {
		credits = append(credits, model.Credit{Artist: "Many", ArtistID: id(5)})
	}

	w := newWorld(t)
	from := &likes{artists: []model.Artist{{ID: id(1), Name: "Ann"}, {Name: "bo"}, {Name: "Twin"}, {Name: "Nobody"}, {ID: id(6), Name: "Watched"}, {ID: "x", Name: "Odd"}}}
	w.UseFavourites(from)
	w.readLikes(context.Background())
	from.artists, from.err = nil, errors.New("down")
	w.readLikes(context.Background())

	want := []Suggestion{{ID: id(2), Name: "Bo", Albums: 1, Liked: true}, {ID: id(1), Name: "Ann", Liked: true}, {ID: id(5), Name: "Many", Albums: suggestFrom}}
	if got := suggest(credits, []model.Watched{{ID: id(6)}}, w.liked); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

// A tag with two IDs in one value names no artist to suggest.
func TestSuggestValid(t *testing.T) {
	credits := make([]model.Credit, suggestFrom)
	for i := range credits {
		credits[i] = model.Credit{ArtistID: ann + "/" + bo, Artist: "Ann & Bo"}
	}
	if got := suggest(credits, nil, nil); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// An announced release is told on its day; a hidden one never.
func TestPassAnnounced(t *testing.T) {
	w := newWorld(t)
	release := time.Now().AddDate(0, 0, 3)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", release.Format(model.DateFormat)), album("2", today())}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Hide(album("2", "").ID); err != nil {
		t.Fatal(err)
	}

	w.pass(t, time.Now())
	got, err := w.Overview()
	if err != nil || len(got.Announced) != 1 || len(got.Fresh) != 0 || len(w.outbox.sent) != 0 {
		t.Fatalf("%+v, %q, %v", got, w.outbox.sent, err)
	}
	w.pass(t, release)
	if len(w.outbox.sent) != 1 {
		t.Errorf("sent %q", w.outbox.sent)
	}
}

// Twenty releases are named, the rest counted, all of them told.
func TestMessageCut(t *testing.T) {
	w := newWorld(t)
	for i := range maxLines + 5 {
		w.source.groups[ann] = append(w.source.groups[ann], album(fmt.Sprint(i), today()))
	}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	w.pass(t, time.Now())
	w.pass(t, time.Now())
	if len(w.outbox.sent) != 1 {
		t.Fatalf("sent %d", len(w.outbox.sent))
	}
	lines := strings.Split(w.outbox.sent[0], "\n")
	if len(lines) != maxLines+2 || lines[len(lines)-1] != "und 5 weitere" {
		t.Errorf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
}

// A hit of the inbox is told once, also when it is reported again after a
// restart; another release of the folder is told anew.
func TestReport(t *testing.T) {
	w := newWorld(t)
	hit := model.Hit{Folder: "prepare/Fog", ReleaseID: "one", Artist: "Ann", Title: "Fog"}
	w.Report(hit)
	w.pass(t, time.Now())
	w.open(t)
	w.Report(hit)
	w.pass(t, time.Now())
	if len(w.outbox.sent) != 1 || w.outbox.sent[0] != "Treffer im Eingang\nTreffer für Ann – Fog (prepare/Fog)" {
		t.Fatalf("sent %q", w.outbox.sent)
	}

	hit.ReleaseID = "two"
	w.Report(hit)
	w.outbox.down = true
	w.pass(t, time.Now())
	w.outbox.down = false
	w.pass(t, time.Now())
	if len(w.outbox.sent) != 2 {
		t.Errorf("sent %q", w.outbox.sent)
	}
}

// The address of the messages is in no log.
func TestNoSecretLogged(t *testing.T) {
	const secret = "s3cretkey"
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, r.URL.String(), http.StatusForbidden)
	}))
	defer refuses.Close()
	client, err := notify.New(refuses.URL+"/notify/"+secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)

	w := newWorld(t)
	w.sender = client
	w.Report(model.Hit{Folder: "prepare/Fog", ReleaseID: "one"})
	w.pass(t, time.Now())
	if !strings.Contains(log.String(), "403") || strings.Contains(log.String(), secret) {
		t.Errorf("log: %s", log.String())
	}
}

// Requests run in the queue of the service, which Run serves.
func TestRun(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", "1990")}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()

	if err := w.AskSearch(model.WatchArtist, " Ann "); err != nil {
		t.Fatal(err)
	}
	if err := w.AskReleases(ann); err != nil {
		t.Fatal(err)
	}
	var found Search
	var page Discography
	for deadline := time.Now().Add(30 * time.Second); !found.Done || page.All != 1; time.Sleep(time.Millisecond) {
		var err error
		if page, err = w.Discography(ann); err != nil || time.Now().After(deadline) {
			t.Fatalf("%+v, %+v, %v", found, page, err)
		}
		found = w.Searched(model.WatchArtist, "Ann")
	}
	if len(found.Found) != 1 || page.Watched || page.Name != ann {
		t.Errorf("%+v, %+v", found, page)
	}
	if err := w.AskReleases("x"); !errors.Is(err, ErrID) {
		t.Errorf("no ID: %v", err)
	}
}

// A label is asked for what it brought out since its day, a series for all.
// Both name the artist of a release, who is also asked for at the plugins.
// An earlier day asks the label anew.
func TestLabelsAndSeries(t *testing.T) {
	w := newWorld(t)
	of := func(id string, artist string) model.ReleaseGroup {
		g := album(id, today())
		g.Artist = artist
		return g
	}
	w.source.groups[ann] = []model.ReleaseGroup{of("1", "Cy"), of("2", "Di")}
	w.source.groups[bo] = []model.ReleaseGroup{of("1", "Cy"), album("3", "1990")}
	w.getter.ready = true
	for kind, id := range map[model.WatchKind]string{model.WatchLabel: ann, model.WatchSeries: bo} {
		if err := w.Watch(kind, []model.Artist{{ID: id, Name: string(kind)}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Watch("band", nil); !errors.Is(err, ErrChoice) {
		t.Errorf("a kind there is not: %v", err)
	}
	profile := model.Watched{ID: ann, Since: today(), Kinds: []string{model.KindAlbum}, Mode: model.WatchFetch, Quality: model.QualityLossless}
	if err := w.SetProfile(profile); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	w.pass(t, now)
	slices.Sort(w.getter.queued)
	if want := []string{"Cy – Title 1 – lossless", "Di – Title 2 – lossless"}; !slices.Equal(w.getter.queued, want) {
		t.Errorf("queued %q", w.getter.queued)
	}
	page, err := w.Overview()
	if err != nil || len(page.Fresh) != 2 {
		t.Fatalf("%+v, %v", page.Fresh, err)
	}
	both := page.Fresh[1]
	if !slices.Equal(both.Artists, []string{"Cy"}) || !slices.Equal(both.Through, []string{"label", "series"}) {
		t.Errorf("%+v", both)
	}

	profile.Since = "2020-01-01"
	if err := w.SetProfile(profile); err != nil {
		t.Fatal(err)
	}
	w.pass(t, now.Add(time.Hour))
	for kind, want := range map[model.WatchKind]string{model.WatchArtist: "Ann", model.WatchLabel: "Ann Records", model.WatchSeries: "Ann Series"} {
		if found, err := w.find(context.Background(), searchKey{kind: kind, name: "Ann"}); err != nil || found[0].Name != want {
			t.Errorf("%s: %+v, %v", kind, found, err)
		}
	}
	if want := []string{"label " + ann + " " + today(), "series " + bo, "label " + ann + " 2020-01-01"}; !slices.Equal(w.source.asked, want) {
		t.Errorf("asked %q", w.source.asked)
	}
}

// An earlier day set while the label is asked for is not lost.
func TestLabelDayWhileAsked(t *testing.T) {
	w := newWorld(t)
	if err := w.Watch(model.WatchLabel, []model.Artist{{ID: ann, Name: "Harbour"}}); err != nil {
		t.Fatal(err)
	}
	w.source.during = func() {
		if err := w.SetProfile(model.Watched{ID: ann, Since: "2020-01-01", Mode: model.WatchTell, Quality: model.QualityLossless}); err != nil {
			t.Error(err)
		}
	}
	w.pass(t, time.Now())
	if want := []string{"label " + ann + " " + today(), "label " + ann + " 2020-01-01"}; !slices.Equal(w.source.asked, want) {
		t.Errorf("asked %q", w.source.asked)
	}
}

// If asking for that earlier day fails, it is tried as soon as any failure.
func TestLabelDayFails(t *testing.T) {
	w := newWorld(t)
	if err := w.Watch(model.WatchLabel, []model.Artist{{ID: ann, Name: "Harbour"}}); err != nil {
		t.Fatal(err)
	}
	w.source.during = func() {
		w.source.err = errors.New("down")
		if err := w.SetProfile(model.Watched{ID: ann, Since: "2020-01-01", Mode: model.WatchTell, Quality: model.QualityLossless}); err != nil {
			t.Error(err)
		}
	}
	now := time.Now()
	w.source.first = true
	w.pass(t, now)
	w.source.err = nil
	w.pass(t, now.Add(retryAfter))
	if len(w.source.asked) != 3 {
		t.Errorf("asked %q", w.source.asked)
	}
}

// Not watched any more, a label stays one, with its name.
func TestLabelUnwatched(t *testing.T) {
	w := newWorld(t)
	for _, asked := range []bool{false, true} {
		if err := w.Watch(model.WatchLabel, []model.Artist{{ID: ann, Name: "Harbour"}}); err != nil {
			t.Fatal(err)
		}
		if asked {
			w.pass(t, time.Now())
		}
		if err := w.Unwatch(ann); err != nil {
			t.Fatal(err)
		}
		page, err := w.Discography(ann)
		if err != nil || page.Kind != model.WatchLabel || page.Name != "Harbour" || page.Watched || page.Asked.IsZero() == asked {
			t.Errorf("asked %v: %+v, %v", asked, page, err)
		}
	}
	w.source.asked = nil
	if err := w.releases(context.Background(), ann, time.Now()); err != nil || len(w.source.asked) != 1 || !strings.HasPrefix(w.source.asked[0], "label ") {
		t.Errorf("asked %q, %v", w.source.asked, err)
	}
}

// A label that has a release of a watched artist too, later and under
// another name, changes nothing for the artist, whatever it is called.
func TestLabelBesideArtist(t *testing.T) {
	for _, label := range []string{"A Records", "Z Records"} {
		for _, mode := range []model.WatchMode{model.WatchTell, model.WatchFetch} {
			w := newWorld(t)
			w.getter.ready = true
			late := album("1", time.Now().AddDate(0, 2, 0).Format(model.DateFormat))
			late.Artist = "Ann feat. Bo"
			w.source.groups[ann], w.source.groups[bo] = []model.ReleaseGroup{album("1", today())}, []model.ReleaseGroup{late}
			watchToFetch(t, w, model.WatchFetch)
			if err := w.Watch(model.WatchLabel, []model.Artist{{ID: bo, Name: label}}); err != nil {
				t.Fatal(err)
			}
			if err := w.SetProfile(model.Watched{ID: bo, Since: today(), Kinds: []string{model.KindAlbum}, Mode: mode, Quality: model.QualityLossless}); err != nil {
				t.Fatal(err)
			}
			w.pass(t, time.Now())
			page, err := w.Overview()
			if err != nil || len(page.Fresh) != 1 || len(page.Announced) != 1 || len(w.outbox.sent) != 1 {
				t.Errorf("%s: %+v, %q, %v", label, page, w.outbox.sent, err)
			}
			if len(w.getter.queued) != 1 || !strings.HasPrefix(w.getter.queued[0], "Ann – Title 1 ") {
				t.Errorf("%s: queued %q", label, w.getter.queued)
			}
		}
	}
}

// The name a suggestion lends (#285) goes with it: asked for its releases, an
// artist gets a name of its own.
func TestSuggestedNameLearned(t *testing.T) {
	w := newWorld(t)
	w.source.groups[bo] = []model.ReleaseGroup{album("1", today())}
	d, err := db.Open(w.path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("INSERT INTO discover_found (pos, artist_id, name, because) VALUES (0, ?, 'Bo', '[]')", bo); err != nil {
		t.Fatal(err)
	}
	if err := w.releases(t.Context(), bo, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("DELETE FROM discover_found"); err != nil {
		t.Fatal(err)
	}
	if page, err := w.Discography(bo); err != nil || page.Name != "Bo" {
		t.Errorf("%q %v", page.Name, err)
	}
}

// One the owner watches has its name, also when a source names it as similar:
// nobody asks for it again.
func TestWatchedNameNotAsked(t *testing.T) {
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today())}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(w.path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("INSERT INTO discover_similar (source, seed, rank, artist_id, name) VALUES ('deezer', ?, 0, ?, 'Ann')", bo, ann); err != nil {
		t.Fatal(err)
	}
	if err := w.releases(t.Context(), ann, time.Now()); err != nil {
		t.Error(err) // the source does not know the name
	}
}

// Each pass of Run is told, when it begins and when it is over (#370).
func TestOnPass(t *testing.T) {
	w := newWorld(t)
	var begun, over atomic.Int32
	w.OnPass(func() func() {
		begun.Add(1)
		return func() { over.Add(1) }
	})
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()

	w.poke()
	for deadline := time.Now().Add(30 * time.Second); over.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no pass told")
		}
	}
	if begun.Load() == 0 {
		t.Error("over, but never begun")
	}
}
