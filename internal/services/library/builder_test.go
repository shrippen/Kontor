package library

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// built are the examples the builder shows for the rules in text.
func built(t *testing.T, s *Service, text string) []Example {
	t.Helper()
	got, err := s.Build(model.MusicWords, text, nil)
	if err != nil || got.Unread != "" || got.Wrong != "" {
		t.Fatalf("%+v, %v", got, err)
	}
	return got.Examples
}

// The builder picks of each kind the album taken in last among those today's
// rules place, also if the rules in the text do not; it invents the others.
func TestBuildExamples(t *testing.T) {
	s := exampleService(t, "Ann/Fog", "Bo/Sea", "Cy/Tide")
	notes := []model.Note{{Folder: "Bo/Sea", Added: time.Unix(5, 0)}, {Folder: "Cy/Tide", Added: time.Unix(9, 0)}}
	if err := s.albums.Note(notes); err != nil {
		t.Fatal(err)
	}
	if err := s.albums.SetShut(model.Shut{"Cy/Tide"}); err != nil {
		t.Fatal(err)
	}

	const rules = "rules: [{when: {comp: '1'}, path: Sampler/$album/$title}, {path: '$albumartist/$year $album/$title'}]"
	got := built(t, s, rules)
	want := Example{Kind: model.ExampleAlbum, Folder: "Bo/Sea", Artist: "Bo", Title: "Sea", New: "Bo/2001 Sea", File: "A.flac", Rule: 2}
	if len(got) != len(model.ExampleKinds) || got[0] != want {
		t.Errorf("%+v, want first %+v", got, want)
	}
	want = Example{Kind: model.ExampleSampler, Artist: "Various Artists", Title: "Küstenfunk", New: "Sampler/Küstenfunk", File: "Ebbe.flac", Rule: 1, When: "comp: 1"}
	if !slices.Contains(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}

	// Unlike the page of the rules it keeps the album without a path.
	got = built(t, s, "rules: [{path: $genre/$title}]")
	if got[0].Folder != "Bo/Sea" || got[0].New != "" {
		t.Errorf("%+v", got[0])
	}
}

// Audiobooks have made-up examples only.
func TestBuildBooks(t *testing.T) {
	got, err := exampleService(t).Build(model.BookWords, "paths:\n  rules:\n    - path: $author/$title/$title\n", nil)
	if err != nil || len(got.Examples) != len(model.BookKinds) {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, e := range got.Examples {
		if e.Folder != "" || e.New != e.Artist+"/"+e.Title || e.Clash {
			t.Errorf("%+v", e)
		}
	}
}

// While the albums take long to pick, the builder says it counts.
func TestBuildCounting(t *testing.T) {
	s := exampleService(t, "Ann/Fog")
	s.UseJobs(jobs.New(), func() (int64, error) { return 0, nil }) // never served
	got, err := s.Build(model.MusicWords, yearRules, nil)
	if err != nil || !got.Counting || got.Examples != nil {
		t.Errorf("%+v, %v", got, err)
	}
}

// The builder says when the folder of an example is taken, as the page of the
// rules does: another album is there, albums of the same artist or title, or
// another example, want it too, or nobody can look into it.
func TestBuildClash(t *testing.T) {
	for _, c := range []struct {
		name    string
		folders []string
		shut    model.Shut
		rules   string
		want    bool
	}{
		{"free", []string{"Ann/Fog", "Bo/Sea"}, nil, yearRules, false},
		{"stays", []string{"Ann/Fog"}, nil, sameRules, false},
		{"another is there", []string{"Ann/2001 Fog", "Ann/Fog"}, nil, yearRules, true},
		{"same artist", []string{"Ann/Fog", "Ann/Sea"}, nil, "rules: [{path: $albumartist/$title}]", true},
		{"same title", []string{"Ann/Fog", "Bo/Fog"}, nil, "rules: [{path: $album/$title}]", true},
		{"another example", []string{"Ann/Fog", "Various Artists/Sea"}, nil, "rules: [{path: $year/$title}]", true},
		{"shut", []string{"Ann/Fog"}, model.Shut{"Ann/2001 Fog"}, yearRules, true},
	} {
		s := exampleService(t, c.folders...)
		added := []model.Note{{Folder: "Ann/Fog", Added: time.Unix(5, 0)}}
		if err := s.albums.Note(added); err != nil {
			t.Fatal(err)
		}
		if err := s.albums.SetShut(c.shut); err != nil {
			t.Fatal(err)
		}
		if got := built(t, s, c.rules)[0]; got.Folder != "Ann/Fog" || got.Clash != c.want {
			t.Errorf("%s: %+v, want taken %v", c.name, got, c.want)
		}
	}
}
