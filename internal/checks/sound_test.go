package checks

import (
	"testing"
	"time"

	"kontor/internal/model"
)

func TestOtherSound(t *testing.T) {
	const minutes = 3 * time.Minute
	tagged := func(id, artist, title string) model.TaggedSound {
		return model.TaggedSound{RecordingID: id, Artist: artist, Title: title, Length: minutes}
	}
	rec := func(id, title string, length time.Duration, artists ...string) model.SoundRecording {
		return model.SoundRecording{ID: id, Title: title, Artists: artists, Length: length}
	}
	hit := func(score float64, r ...model.SoundRecording) model.SoundHit {
		return model.SoundHit{Score: score, Recordings: r}
	}
	other := rec("b", "Fog (live)", minutes, "Ann")
	sea := rec("c", "Open Sea", 4*time.Minute, "Ann")

	for name, c := range map[string]struct {
		tags model.TaggedSound
		hits []model.SoundHit
		want string // ID of the recording reported
	}{
		"another song":           {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea)}, "c"},
		"live of its own name":   {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, other)}, "b"},
		"the tagged one":         {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("a", "Rain", minutes, "Bo"))}, ""},
		"among several":          {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea, rec("a", "Fog", minutes, "Ann"))}, ""},
		"in a weaker result":     {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea), hit(0.85, rec("a", "Fog", minutes))}, ""},
		"merged ID, same name":   {tagged("a", "Ann feat. Bo", "Fog"), []model.SoundHit{hit(0.99, rec("d", "FOG", minutes, "Ann"))}, ""},
		"remaster":               {tagged("a", "Ann", "Fog - 2011 Remaster"), []model.SoundHit{hit(0.99, rec("d", "Fog", minutes, "Ann"))}, ""},
		"cover of another":       {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("d", "Fog", minutes, "Cy"))}, "d"},
		"no recording":           {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99)}, ""},
		"no name":                {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("d", "", 0))}, ""},
		"not alike enough":       {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.94, sea)}, ""},
		"nothing":                {tagged("a", "Ann", "Fog"), nil, ""},
		"untitled":               {tagged("a", "Ann", ""), []model.SoundHit{hit(0.99, sea)}, ""},
		"no ID, name and length": {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea)}, "c"},
		"no ID, name only":       {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("c", "Open Sea", minutes+10*time.Second))}, ""},
		"no ID, length only":     {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("c", "Fog", 5*time.Minute))}, ""},
		"no ID, longer name":     {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("c", "Fog (live)", 5*time.Minute))}, ""},
		"no ID, length unknown":  {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("c", "Open Sea", 0))}, ""},
	} {
		got, off, ok := OtherSound(c.tags, c.hits)
		if off != model.SoundOther {
			t.Error(name, "off:", off)
		}
		if got.ID != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v, want %q", name, got.ID, ok, c.want)
		}
	}
}

// The same title and artist, but live against studio.
func TestOtherSoundLive(t *testing.T) {
	live, studio, comp := []string{model.KindLive}, []string{}, []string{model.KindCompilation}
	rec := func(id string, groups ...[]string) model.SoundRecording {
		return model.SoundRecording{ID: id, Title: "Fog", Artists: []string{"Ann"}, Groups: groups}
	}
	hit := func(score float64, r ...model.SoundRecording) model.SoundHit {
		return model.SoundHit{Score: score, Recordings: r}
	}
	tagged := func(change func(*model.TaggedSound)) model.TaggedSound {
		out := model.TaggedSound{RecordingID: "a", Artist: "Ann", Title: "Fog", Album: "Grey", ReleaseType: []string{"album"}}
		if change != nil {
			change(&out)
		}
		return out
	}
	typed := tagged(func(s *model.TaggedSound) { s.ReleaseType = []string{"album", "live"} })
	heardLive := []model.SoundHit{hit(0.99, rec("b", live, live))}
	heardStudio := []model.SoundHit{hit(0.99, rec("b", studio))}

	for name, c := range map[string]struct {
		tags model.TaggedSound
		hits []model.SoundHit
		want model.SoundOff // "": no hint
	}{
		"live":                   {tagged(nil), heardLive, model.SoundLive},
		"one without groups too": {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live), rec("c"))}, model.SoundLive},
		"tagged ID among them":   {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live)), hit(0.85, rec("a"))}, ""},
		"also on a studio one":   {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live, studio))}, ""},
		"another recording not":  {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live), rec("c", comp))}, ""},
		"a second sure hit not":  {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live)), hit(0.96, rec("c", studio))}, ""},
		"a weak hit does not":    {tagged(nil), []model.SoundHit{hit(0.99, rec("b", live)), hit(0.85, rec("c", studio))}, model.SoundLive},
		"no group known":         {tagged(nil), []model.SoundHit{hit(0.99, rec("b"))}, ""},
		"typed live":             {typed, heardLive, ""},
		"album says live":        {tagged(func(s *model.TaggedSound) { s.Album = "Live at the Hall" }), heardLive, ""},
		"album says unplugged":   {tagged(func(s *model.TaggedSound) { s.Album = "Unplugged" }), heardLive, ""},
		"album says in concert":  {tagged(func(s *model.TaggedSound) { s.Album = "Ann In Concert" }), heardLive, ""},
		"title says live":        {tagged(func(s *model.TaggedSound) { s.Title = "Fog (live)" }), []model.SoundHit{hit(0.99, model.SoundRecording{ID: "b", Title: "Fog (live)", Groups: [][]string{live}})}, ""},
		"alive is not live":      {tagged(func(s *model.TaggedSound) { s.Album = "Alive" }), heardLive, model.SoundLive},
		"no ID":                  {tagged(func(s *model.TaggedSound) { s.RecordingID = "" }), heardLive, ""},
		"studio":                 {typed, heardStudio, model.SoundStudio},
		"studio, album named":    {tagged(func(s *model.TaggedSound) { s.Album = "Live at the Hall" }), heardStudio, ""},
		"studio or compilation":  {typed, []model.SoundHit{hit(0.99, rec("b", studio, comp))}, ""},
		"studio, ID among them":  {typed, []model.SoundHit{hit(0.99, rec("a", studio))}, ""},
		"studio, no group known": {typed, []model.SoundHit{hit(0.99, rec("b"))}, ""},
		"studio, no ID":          {model.TaggedSound{Artist: "Ann", Title: "Fog", ReleaseType: []string{"live"}}, heardStudio, ""},
	} {
		got, off, ok := OtherSound(c.tags, c.hits)
		if off != c.want || ok != (c.want != "") || ok == (got.ID == "") {
			t.Errorf("%s: %q %q %v, want %q", name, got.ID, off, ok, c.want)
		}
	}
}
