package inbox

import (
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/wrkit"
)

// The hint that storing adds the album twice belongs to a release found
// in another folder; a folder the import would take is not twice (E-10).
func TestThereKind(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	err = albums.Put([]model.Entry{
		{Album: model.Album{Folder: "A/One", ReleaseID: "rel-1"}},
		{Album: model.Album{Folder: "B/Two", ReleaseID: "rel-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, albums, Rules{}, jobs.New())
	row := func(release, existing string) Result {
		return Result{Found: model.Found{Folder: "preview/x", Existing: existing, Candidates: []model.Candidate{{ReleaseID: release}}}}
	}

	stale := func(r Result) Result {
		r.Stale = true
		return r
	}

	for _, c := range []struct {
		name    string
		result  Result
		planned model.Change
		folder  string
		twice   bool
	}{
		{"same release, another folder", row("rel-2", ""), model.Change{}, "B/Two", true},
		{"preview into the taken folder", row("rel-2", ""), model.Change{ID: 1, Folder: "B/Two"}, "B/Two", false},
		{"preview into a folder of another release", row("rel-9", ""), model.Change{ID: 1, Folder: "A/One"}, "A/One", false},
		{"import ran into it", row("rel-9", "A/One"), model.Change{}, "A/One", false},
		{"stale preview: the best release counts", stale(row("rel-2", "")), model.Change{ID: 1, Folder: "A/One"}, "B/Two", true},
	} {
		cat, err := s.read([]asked{{c.result, c.planned}})
		got := thereIn(c.result, c.planned, cat)
		if err != nil || got == nil {
			t.Fatalf("%s: %+v %v", c.name, got, err)
		}
		if got.Folder != c.folder || got.Twice() != c.twice {
			t.Errorf("%s: %s twice %v, want %s %v", c.name, got.Folder, got.Twice(), c.folder, c.twice)
		}
	}
}

// An album is found under either name of its artist, the credited one or the
// one an import writes, also for a release only the preview names.
func TestThereOtherArtist(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{
		{Album: model.Album{Folder: "J/Piano", ReleaseID: "old", Artist: "Joe Hisaishi", Title: "Piano"}},
		{Album: model.Album{Folder: "K/Sea", ReleaseID: "old-2", Artist: "久石譲", Title: "Sea"}},
	}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, albums, Rules{}, jobs.New())

	for title, want := range map[string]string{"Piano": "J/Piano", "Sea": "K/Sea"} {
		written := model.Tags{model.TagReleaseID: {"new"}, model.TagAlbum: {title}, model.TagAlbumArtist: {"Joe Hisaishi"}, model.TagAlbumArtistCredit: {"久石譲"}}
		hit := completed(model.Candidate{ReleaseID: "new", Title: title, Artist: "久石譲"}, model.Release{Tracks: []model.ReleaseTrack{{Tags: written}}})
		planned := model.Change{ID: 1, Folder: "new", Steps: []model.Step{{Kind: model.StepCopy, After: written}}}
		for name, row := range map[string]asked{
			"searched":  {Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{hit}}}, model.Change{}},
			"previewed": {Result{Found: model.Found{Folder: "preview/x"}}, planned},
			"by its source": {Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{
				completed(model.Candidate{ReleaseID: "new", Title: title}, model.Release{Tracks: []model.ReleaseTrack{{Tags: written}}})}}}, model.Change{}},
			"searched long ago": {Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{{ReleaseID: "new", Title: title, Artist: "久石譲"}}}}, planned},
		} {
			cat, err := s.read([]asked{row})
			got := thereIn(row.r, row.planned, cat)
			if err != nil || got == nil || got.Folder != want || got.Kind != ThereNames {
				t.Errorf("%s, %s: %+v %v", title, name, got, err)
			}
		}
	}
}

// Also when the release credits the English name already, so the tags
// written no longer say the original one.
func TestThereCreditedEnglish(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "K/Sea", ReleaseID: "old", Artist: "久石譲", Title: "Sea"}}}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, albums, Rules{}, jobs.New())

	release, err := wrkit.ParseRelease([]byte(`{"id":"new","title":"Sea","artist-credit":[{"name":"Joe Hisaishi",
		"artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}],
		"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	hit := completed(model.Candidate{ReleaseID: "new", Title: "Sea", Artist: "Joe Hisaishi"}, wrkit.EnglishArtists(release))
	r := Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{hit}}}

	cat, err := s.read([]asked{{r, model.Change{}}})
	got := thereIn(r, model.Change{}, cat)
	if err != nil || got == nil || got.Folder != "K/Sea" || got.Kind != ThereNames {
		t.Errorf("there %+v %v, want K/Sea by its names", got, err)
	}
}

// The release of a preview that replaces an album is found behind the
// steps that put the old one in the trash.
func TestThereReplacePlan(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "B/Two", ReleaseID: "rel-2"}}}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, albums, Rules{}, jobs.New())

	planned := model.Change{ID: 1, Folder: "A/New", Replaces: "B/Two", Steps: []model.Step{
		{Kind: model.StepMove},
		{Kind: model.StepCopy, After: model.Tags{model.TagReleaseID: {"rel-2"}}},
	}}
	r := Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{{ReleaseID: "rel-1"}, {ReleaseID: "rel-2"}}}}
	cat, err := s.read([]asked{{r, planned}})
	got := thereIn(r, planned, cat)
	if err != nil || got == nil || got.Folder != "B/Two" || got.Release != "rel-2" {
		t.Errorf("there %+v %v, want B/Two for rel-2", got, err)
	}
}

// A release the owner named, which the search did not find, is compared by
// the names its preview writes.
func TestThereNamedPlan(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "B/Two", Artist: "Bo", Title: "Two"}}}); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, nil, nil, albums, Rules{}, jobs.New())

	planned := model.Change{ID: 1, Folder: "A/New", Steps: []model.Step{
		{Kind: model.StepCopy, After: model.Tags{model.TagReleaseID: {"own"}, model.TagAlbumArtist: {"Bo"}, model.TagAlbum: {"Two"}}},
	}}
	r := Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{{ReleaseID: "rel-1", Artist: "Cy", Title: "Three"}}}}
	cat, err := s.read([]asked{{r, planned}})
	got := thereIn(r, planned, cat)
	if err != nil || got == nil || got.Folder != "B/Two" || got.Release != "own" {
		t.Errorf("there %+v %v, want B/Two for own", got, err)
	}
}
