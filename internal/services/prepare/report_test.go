package prepare

import (
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/settings"
)

// Each field of an import is told by where it comes from, and only by track
// where the tracks differ (#291).
func TestFieldSources(t *testing.T) {
	rules, err := plan.NewTagRules(settings.Tags{Keep: []string{"LABEL"}, Remove: []string{"ENCODER"}})
	if err != nil {
		t.Fatal(err)
	}
	p := &Planner{rules: Rules{Tags: rules}}
	track := func(n, label string, more model.Tags) model.Track {
		tags := model.Tags{"TRACKNUMBER": {n}, "LABEL": {label}, "ENCODER": {"x"}, "MOOD": {"wet"}, "COMPOSER": {"Mine"}}
		for name, values := range more {
			tags[name] = values
		}
		return model.Track{Place: model.Place{Root: model.RootInbox, Rel: "a/" + n}, Tags: tags}
	}
	tracks := []model.Track{track("1", "Own", nil), track("2", "Own", model.Tags{"TITLE": {"Fog"}})}
	proposal := func(title string) model.Tags {
		return model.Tags{"TITLE": {title}, "LABEL": {"Theirs"}, "COMPOSER": {"Other"}}
	}
	release := []model.ReleaseTrack{{Tags: proposal("Harbour")}, {Tags: proposal("Fog")}}
	by := decided{release: "id", proposed: proposedBy(tracks, release),
		terms: terms{releaseID: "id", kept: protected{tags: []string{"COMPOSER"}, tracks: tracks}}}
	for i, track := range tracks {
		want := p.wanted(track, proposal([]string{"Harbour", "Fog"}[i]), by.terms)
		want["GENRE"] = []string{"Folk"}                  // as classify adds it
		want["BPM"] = []string{"90"}                      // as describe adds it
		want["REPLAYGAIN_TRACK_GAIN"] = []string{"-2 dB"} // as louden adds it
		by.wishes = append(by.wishes, plan.Wish{Track: track, Tags: want, Path: "A/B/" + []string{"1.flac", "2.flac"}[i]})
	}
	by.sides = []plan.Side{{From: model.Place{Rel: "a/Folder.jpg"}, Path: "A/B/cover.jpg"}, {Path: "A/B/1.lrc"}}
	by.made.written = []plan.Written{{Path: "A/B/2.lrc"}}
	by.made.lyrics = map[string]model.LyricSource{"A/B/2.lrc": model.SourceLRCLIB}

	got := map[string][]model.FieldFrom{}
	for _, field := range p.fieldsOf(by) {
		got[field.Name] = field.From
	}
	one := func(source model.FieldSource) []model.FieldFrom { return []model.FieldFrom{{Source: source}} }
	for name, want := range map[string][]model.FieldFrom{
		"TITLE":                 one(model.SrcMusicBrainz),
		"LABEL":                 one(model.SrcRule),
		"ENCODER":               one(model.SrcRule),
		"COMPOSER":              one(model.SrcOwner),
		"MOOD":                  one(model.SrcFile),
		"GENRE":                 one(model.SrcLastFM),
		"BPM":                   one(model.SrcMeasured),
		"REPLAYGAIN_TRACK_GAIN": one(model.SrcMeasured),
		model.FieldCover:        {{Source: model.SrcFolder, Detail: "Folder.jpg"}},
		model.FieldLyrics: {{Source: model.SrcFolder, Tracks: []string{"1"}},
			{Source: model.SrcLyrics, Detail: string(model.SourceLRCLIB), Tracks: []string{"2"}}},
	} {
		if !reflect.DeepEqual(got[name], want) {
			t.Errorf("%s: %+v, want %+v", name, got[name], want)
		}
	}
}

// The cover taken out of the tracks and that of the album completed are told.
func TestCoverSources(t *testing.T) {
	for want, by := range map[model.FieldSource]decided{
		model.SrcEmbedded: {made: newFiles{written: []plan.Written{{Path: "A/B/cover.jpg"}}}},
		model.SrcArchive:  {made: newFiles{written: []plan.Written{{Path: "A/B/cover.jpg"}}, cover: model.ArchiveFound}},
		model.SrcThere:    {album: &joined{covered: true}},
	} {
		out := &sources{tracks: 2, found: map[string][]model.FieldFrom{}}
		fileSources(out, nil, by)
		if got := out.found[model.FieldCover]; len(got) != 1 || got[0].Source != want {
			t.Errorf("%+v, want %s", got, want)
		}
	}
}

// A report keeps the best releases of the search and the chosen one, also
// beyond those.
func TestReportedReleases(t *testing.T) {
	var searched []model.Candidate
	for _, id := range "abcdefghijkl" {
		searched = append(searched, model.Candidate{ReleaseID: string(id), Match: 90, Tied: id == 'a'})
	}
	got := (&Planner{}).reportOf(decided{searched: searched, release: "l", origin: model.OriginOwner})
	if len(got.Candidates) != mostReported || got.Chosen == nil || got.Chosen.ID != "l" || got.Why != model.ChoicePicked {
		t.Errorf("%+v", got)
	}
}

// fieldsFrom are the sources of each field of one import of these tracks.
func fieldsFrom(p *Planner, by decided) map[string][]model.FieldFrom {
	got := map[string][]model.FieldFrom{}
	for _, field := range p.fieldsOf(by) {
		got[field.Name] = field.From
	}
	return got
}

// oneTrack is an import of one file with these tags, which gets these.
func oneTrack(had, proposed, want model.Tags) decided {
	place := model.Place{Root: model.RootInbox, Rel: "a/1"}
	return decided{release: "id", terms: terms{releaseID: "id"}, proposed: map[model.Place]model.Tags{place: proposed},
		wishes: []plan.Wish{{Track: model.Track{Place: place, Tags: had}, Tags: want, Path: "A/B/1.flac"}}}
}

func wantSources(t *testing.T, got map[string][]model.FieldFrom, want map[string]model.FieldSource) {
	t.Helper()
	for name, source := range want {
		if from := got[name]; len(from) != 1 || from[0].Source != source {
			t.Errorf("%s: %+v, want %s", name, from, source)
		}
	}
}

// An old spelling of a tag is the same field, told once.
func TestFieldOldSpelling(t *testing.T) {
	proposed := model.Tags{"DATE": {"2018-05-04"}}
	got := fieldsFrom(&Planner{}, oneTrack(model.Tags{"YEAR": {"2018"}}, proposed, model.Tags{"DATE": {"2018-05-04"}, "YEAR": nil}))
	if _, there := got["YEAR"]; there || len(got) != 1 {
		t.Errorf("%+v, want DATE alone", got)
	}
	wantSources(t, got, map[string]model.FieldSource{"DATE": model.SrcMusicBrainz})
}

// A protected field is the owner's only where the value is that of the album there.
func TestFieldProtected(t *testing.T) {
	old := []model.Track{{Tags: model.Tags{"TRACKNUMBER": {"1"}, "COMPOSER": {"Mine"}}}}
	for name, c := range map[string]struct {
		had, want model.Tags
		genre     model.FieldSource
	}{
		"from Last.fm":  {model.Tags{}, model.Tags{"GENRE": {"Folk"}}, model.SrcLastFM},
		"from the file": {model.Tags{"GENRE": {"Rock"}}, model.Tags{}, model.SrcFile},
	} {
		t.Run(name, func(t *testing.T) {
			c.want["COMPOSER"] = []string{"Mine"}
			by := oneTrack(c.had, model.Tags{"GENRE": {"Pop"}, "COMPOSER": {"Other"}}, c.want)
			by.terms.kept = protected{tags: []string{"GENRE", "COMPOSER"}, tracks: old}
			wantSources(t, fieldsFrom(&Planner{}, by), map[string]model.FieldSource{"GENRE": c.genre, "COMPOSER": model.SrcOwner})
		})
	}
}

// A loudness tag the measuring takes away is not the doing of a rule.
func TestFieldLoudnessRemoved(t *testing.T) {
	rules, err := plan.NewTagRules(settings.Tags{Remove: []string{"R128_TRACK_GAIN"}})
	if err != nil {
		t.Fatal(err)
	}
	had := model.Tags{"REPLAYGAIN_ALBUM_GAIN": {"-1 dB"}, "R128_TRACK_GAIN": {"5"}}
	by := oneTrack(had, model.Tags{}, model.Tags{"REPLAYGAIN_ALBUM_GAIN": nil, "R128_TRACK_GAIN": nil})
	wantSources(t, fieldsFrom(&Planner{rules: Rules{Tags: rules}}, by),
		map[string]model.FieldSource{"REPLAYGAIN_ALBUM_GAIN": model.SrcMeasured, "R128_TRACK_GAIN": model.SrcRule})
}

// Two files of lyrics of one track name it once.
func TestFieldLyricsTwice(t *testing.T) {
	by := oneTrack(model.Tags{}, nil, model.Tags{})
	by.wishes = append(by.wishes, plan.Wish{Track: model.Track{Place: model.Place{Rel: "a/2"}}, Path: "A/B/2.flac"})
	by.sides = []plan.Side{{Path: "A/B/1.lrc"}, {Path: "A/B/1.txt"}}
	got := fieldsFrom(&Planner{}, by)[model.FieldLyrics]
	if len(got) != 1 || !reflect.DeepEqual(got[0].Tracks, []string{"1"}) {
		t.Errorf("%+v, want track 1 once", got)
	}
}
