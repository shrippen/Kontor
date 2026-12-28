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
	by.written = []plan.Written{{Path: "A/B/2.lrc"}}
	by.lyrics = map[string]model.LyricSource{"A/B/2.lrc": model.SourceLRCLIB}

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
		model.SrcEmbedded: {written: []plan.Written{{Path: "A/B/cover.jpg"}}},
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
