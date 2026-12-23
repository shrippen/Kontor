package waiting

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

func track(rel string, length time.Duration, tags ...string) model.Track {
	t := model.Track{Place: model.Place{Root: model.RootInbox, Rel: rel}, Length: length, Tags: model.Tags{}}
	for i := 0; i+1 < len(tags); i += 2 {
		t.Tags[tags[i]] = append(t.Tags[tags[i]], tags[i+1])
	}
	return t
}

// Without tags the folders are the discs, and the names give number and
// title.
func TestFromNames(t *testing.T) {
	bare := fromFiles(model.Folder{Place: model.Place{Rel: "prepare/Ann & Bo - Fog - Live"}, Tracks: []model.Track{
		track("prepare/Fog/CD2/01 - Sea.flac", time.Second), track("prepare/Fog/CD1/02. Two.flac", 2*time.Second), track("prepare/Fog/CD1/01 One.flac", 0),
		track("prepare/Fog/CD1/1999.flac", 0),
	}, Others: []model.File{{Name: "Cover.JPG"}, {Name: "log.txt"}}})
	want := []model.DraftDisc{
		{Tracks: []model.DraftTrack{{Number: "1", Title: "One", Artist: "Ann & Bo"}, {Number: "2", Title: "Two", Artist: "Ann & Bo", Length: 2 * time.Second}, {Number: "3", Title: "1999", Artist: "Ann & Bo"}}},
		{Tracks: []model.DraftTrack{{Number: "1", Title: "Sea", Artist: "Ann & Bo", Length: time.Second}}},
	}
	if !reflect.DeepEqual(bare.Discs, want) || !reflect.DeepEqual(bare.Pictures, []string{"Cover.JPG"}) || bare.Artist != "Ann & Bo" || bare.Title != "Fog - Live" {
		t.Errorf("%+v", bare)
	}
}

// With tags they count, in any order of the files.
func TestFromTags(t *testing.T) {
	tagged := fromFiles(model.Folder{Tracks: []model.Track{
		track("a/x.flac", 0, "TITLE", "Later", "TRACKNUMBER", "10/10", "DISCNUMBER", "1", "ARTIST", "Bo", "ALBUM", "Fog"),
		track("a/y.flac", 0, "TITLE", "Sooner", "TRACKNUMBER", "9", "DISCNUMBER", "1", "ARTIST", "Ann", "DATE", "2026-05-00", "RELEASECOUNTRY", "de",
			"BARCODE", "4 006381-333931", "RELEASETYPE", "album; live", "MEDIA", "CD", "LABEL", "Sea", "CATALOGNUMBER", "S 1"),
	}})
	want := model.Draft{Title: "Fog", Artist: various, Date: "2026-05", Country: "DE", Barcode: "4006381333931",
		Kind: model.KindAlbum, Secondary: []string{model.KindLive}, Label: "Sea", CatalogNumber: "S 1",
		Discs: []model.DraftDisc{{Format: "CD", Tracks: []model.DraftTrack{{Number: "9", Title: "Sooner", Artist: "Ann"}, {Number: "10", Title: "Later", Artist: "Bo"}}}}}
	if !reflect.DeepEqual(tagged, want) {
		t.Errorf("%+v", tagged)
	}
}

// catalogue knows one release by barcode and address, another by name.
type catalogue struct {
	asked []string
	err   error
}

func (c *catalogue) Search(_ context.Context, q model.Query) ([]model.Candidate, error) {
	c.asked = append(c.asked, q.Artist+"/"+q.Album)
	return []model.Candidate{{ReleaseID: "one"}, {ReleaseID: "two"}}, c.err
}

func (c *catalogue) ByAddress(_ context.Context, address string) ([]model.Candidate, error) {
	c.asked = append(c.asked, address)
	return []model.Candidate{{ReleaseID: "one"}}, nil
}

func (c *catalogue) ByBarcode(_ context.Context, code string) ([]model.Candidate, error) {
	c.asked = append(c.asked, code)
	return []model.Candidate{{ReleaseID: "one"}}, nil
}

const fog = "prepare/Fog"

type world struct {
	*Service
	source  *catalogue
	drafts  *repos.Drafts
	matches *repos.Matches
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	w := &world{source: &catalogue{}, drafts: repos.NewDrafts(d), matches: repos.NewMatches(d)}
	if err := w.matches.Set(model.Found{Folder: fog}); err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	w.Service = New(files.Folders{model.RootInbox: t.TempDir()}, w.drafts, w.matches, w.source, queue)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	return w
}

// settled waits until nothing runs for the folder.
func (w *world) settled(t *testing.T) Page {
	t.Helper()
	for range 2000 {
		page, err := w.Page(fog)
		if err != nil {
			t.Fatal(err)
		}
		if !page.Working && !page.Checking {
			return page
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("it never ends")
	return Page{}
}

func draft() model.Draft {
	return model.Draft{Title: "Fog", Artist: "Ann", Pictures: []string{"cover.jpg"},
		Discs: []model.DraftDisc{{Tracks: []model.DraftTrack{{Number: "1", Title: "One", Length: 90 * time.Second}}}}}
}

// A saved draft is asked for by barcode, source and names, each release is
// named once; lengths and pictures stay those of the files. A failure shows.
func TestSaveChecks(t *testing.T) {
	w := newWorld(t)
	if err := w.Save(fog, draft()); !errors.Is(err, ErrNoDraft) {
		t.Errorf("%v", err)
	}
	if err := w.drafts.Set("Fog", draft(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := w.matches.SetSource("Fog", "https://shop.example/1"); err != nil {
		t.Fatal(err)
	}

	mine := draft()
	mine.Barcode, mine.Country, mine.Date, mine.Pictures = "4 006381 333931", "de", "2026-12", nil
	mine.Discs[0].Tracks[0] = model.DraftTrack{Number: "A1", Title: "Uno", Artist: "Ann"}
	if err := w.Save(fog, mine); err != nil {
		t.Fatal(err)
	}
	page := w.settled(t)
	if want := []string{"4006381333931", "https://shop.example/1", "Ann/Fog"}; !reflect.DeepEqual(w.source.asked, want) {
		t.Errorf("asked %q", w.source.asked)
	}
	if len(page.Known) != 2 || page.Checked.IsZero() || page.Country != "DE" || !reflect.DeepEqual(page.Pictures, []string{"cover.jpg"}) ||
		page.Discs[0].Tracks[0] != (model.DraftTrack{Number: "A1", Title: "Uno", Artist: "Ann", Length: 90 * time.Second}) {
		t.Errorf("%+v", page)
	}

	w.source.err = errors.New("busy")
	if err := w.Save(fog, page.Draft); err != nil {
		t.Fatal(err)
	}
	if page := w.settled(t); page.Failed == nil || !page.Checked.IsZero() {
		t.Errorf("%+v", page)
	}
}

func TestSaveRefuses(t *testing.T) {
	w := newWorld(t)
	if err := w.drafts.Set("Fog", draft(), time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*model.Draft){
		"date": func(d *model.Draft) { d.Date = "soon" }, "country": func(d *model.Draft) { d.Country = "Germany" },
		"barcode": func(d *model.Draft) { d.Barcode = "12" }, "disc": func(d *model.Draft) { d.Discs = nil },
		"track": func(d *model.Draft) { d.Discs[0].Tracks = nil },
	} {
		bad := draft()
		spoil(&bad)
		if err := w.Save(fog, bad); !errors.Is(err, ErrDraft) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.Page("prepare/Other"); !errors.Is(err, ErrNoFolder) {
		t.Errorf("%v", err)
	}
}

func TestHarmony(t *testing.T) {
	for _, c := range []struct{ source, code, want string }{
		{"", "", ""}, {"", model.NoBarcode, ""},
		{"", "4006381333931", "category=default&gtin=4006381333931"},
		{"https://a.example/1?id=2", "4006381333931", "url=https%3A%2F%2Fa.example%2F1%3Fid%3D2"},
	} {
		got := lookup(c.source, c.code)
		if _, query, _ := strings.Cut(got, "?"); query != c.want {
			t.Errorf("%q %q: %s", c.source, c.code, got)
		}
	}
	if Entered(url.Values{"release_mbid": {"x\"><b>"}}) != "" {
		t.Error("what is no ID passes")
	}
}
