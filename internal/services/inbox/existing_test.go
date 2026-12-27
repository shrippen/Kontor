package inbox

import (
	"encoding/json"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

// The hint that storing adds the album twice belongs to a release found
// in another folder; a folder the import would take is not twice (E-10).
func TestThereKind(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	err := albums.Put([]model.Entry{
		{Album: model.Album{Folder: "A/One", ReleaseID: "rel-1"}},
		{Album: model.Album{Folder: "B/Two", ReleaseID: "rel-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := newService(nil, nil, nil, nil, nil, albums, prepare.Rules{}, jobs.New())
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
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{
		{Album: model.Album{Folder: "J/Piano", ReleaseID: "old", Artist: "Joe Hisaishi", Title: "Piano"}},
		{Album: model.Album{Folder: "K/Sea", ReleaseID: "old-2", Artist: "久石譲", Title: "Sea"}},
	}); err != nil {
		t.Fatal(err)
	}
	s := newService(nil, nil, nil, nil, nil, albums, prepare.Rules{}, jobs.New())

	for title, want := range map[string]string{"Piano": "J/Piano", "Sea": "K/Sea"} {
		written := model.Tags{model.TagReleaseID: {"new"}, model.TagAlbum: {title}, model.TagAlbumArtist: {"Joe Hisaishi"}, model.TagAlbumArtistCredit: {"久石譲"}}
		// The hits of a search, with both names: prepare.TestCompletedNames.
		hit := model.Candidate{ReleaseID: "new", Title: title, Artist: "久石譲", OtherArtist: "Joe Hisaishi", Tracks: 1}
		sourced := model.Candidate{ReleaseID: "new", Title: title, Artist: "Joe Hisaishi", OtherArtist: "久石譲", Tracks: 1}
		planned := model.Change{ID: 1, Folder: "new", Steps: []model.Step{{Kind: model.StepCopy, After: written}}}
		for name, row := range map[string]asked{
			"searched":          {Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{hit}}}, model.Change{}},
			"previewed":         {Result{Found: model.Found{Folder: "preview/x"}}, planned},
			"by its source":     {Result{Found: model.Found{Folder: "preview/x", Candidates: []model.Candidate{sourced}}}, model.Change{}},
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
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "K/Sea", ReleaseID: "old", Artist: "久石譲", Title: "Sea"}}}); err != nil {
		t.Fatal(err)
	}
	s := newService(nil, nil, nil, nil, nil, albums, prepare.Rules{}, jobs.New())

	hit := model.Candidate{ReleaseID: "new", Title: "Sea", Artist: "Joe Hisaishi", OtherArtist: "久石譲", Tracks: 1}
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
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "B/Two", ReleaseID: "rel-2"}}}); err != nil {
		t.Fatal(err)
	}
	s := newService(nil, nil, nil, nil, nil, albums, prepare.Rules{}, jobs.New())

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
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "B/Two", Artist: "Bo", Title: "Two"}}}); err != nil {
		t.Fatal(err)
	}
	s := newService(nil, nil, nil, nil, nil, albums, prepare.Rules{}, jobs.New())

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

// A release the owner chose that is no hit of the search is compared by all its
// names too: in the preview and when he assigns the files by hand (E-08).
func TestThereNamesNoHit(t *testing.T) {
	const release = "11111111-2222-3333-4444-555555555555"
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "F/Nocturnes", ReleaseID: "old", Artist: "Fryderyk Chopin", Title: "Nocturnes"}}}); err != nil {
		t.Fatal(err)
	}
	// The answer MusicBrainz gave for the preview or the assignment.
	kept, err := wrkit.ParseRelease([]byte(`{"id":"` + release + `","title":"Nocturnes","artist-credit":[{"name":"Chopin","artist":{"id":"c","name":"Fryderyk Chopin","country":"PL",
		"aliases":[{"locale":"en","type":"Artist name","primary":true,"name":"Frédéric Chopin"}]}}],"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(kept)
	if err != nil {
		t.Fatal(err)
	}
	answers := repos.NewAnswers(d)
	if err := answers.Set(model.AnswersRelease, release, string(data), time.Now()); err != nil {
		t.Fatal(err)
	}
	rules := prepare.Rules{Names: settings.DefaultArtistLanguage()}
	s := newService(nil, nil, nil, nil, nil, albums, rules, jobs.New())
	s.prep.Remember(answers, time.Hour, time.Hour)

	written := model.Tags{model.TagReleaseID: {release}, model.TagAlbum: {"Nocturnes"}, model.TagAlbumArtist: {"Frédéric Chopin"}, model.TagAlbumArtistCredit: {"Chopin"}}
	planned := model.Change{ID: 1, Folder: "new", Steps: []model.Step{{Kind: model.StepCopy, After: written}}}
	paired := Result{Found: model.Found{Folder: "preview/x"}}
	paired.assigned = assignedTo(paired, model.Pairing{Release: release, Title: "Nocturnes", Artist: "Frédéric Chopin"})
	for name, row := range map[string]asked{
		"previewed": {Result{Found: model.Found{Folder: "preview/x"}}, planned},
		"by hand":   {paired, model.Change{}},
	} {
		cat, err := s.read([]asked{row})
		got := thereIn(row.r, row.planned, cat)
		if err != nil || got == nil || got.Folder != "F/Nocturnes" || got.Kind != ThereNames {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
