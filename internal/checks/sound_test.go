package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestOtherSound(t *testing.T) {
	tagged := func(id, artist, title string) model.TaggedSound {
		return model.TaggedSound{RecordingID: id, Artist: artist, Title: title}
	}
	rec := func(id, title string, artists ...string) model.SoundRecording {
		return model.SoundRecording{ID: id, Title: title, Artists: artists}
	}
	hit := func(score float64, r ...model.SoundRecording) model.SoundHit {
		return model.SoundHit{Score: score, Recordings: r}
	}
	sea := rec("c", "Open Sea", "Ann")

	for name, c := range map[string]struct {
		tags model.TaggedSound
		hits []model.SoundHit
		want string // ID of the recording reported
	}{
		"another song":         {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea)}, "c"},
		"the tagged one":       {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("a", "Rain", "Bo"))}, ""},
		"among several":        {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea, rec("a", "Fog", "Ann"))}, ""},
		"in a weaker result":   {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea), hit(0.85, rec("a", "Fog"))}, ""},
		"merged ID, same name": {tagged("a", "Ann feat. Bo", "Fog"), []model.SoundHit{hit(0.99, rec("d", "FOG", "Ann"))}, ""},
		"remaster":             {tagged("a", "Ann", "Fog - 2011 Remaster"), []model.SoundHit{hit(0.99, rec("d", "Fog", "Ann"))}, ""},
		"cover of another":     {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("d", "Fog", "Cy"))}, ""},
		"no recording":         {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99)}, ""},
		"no name":              {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("d", ""))}, ""},
		"not alike enough":     {tagged("a", "Ann", "Fog"), []model.SoundHit{hit(0.94, sea)}, ""},
		"nothing":              {tagged("a", "Ann", "Fog"), nil, ""},
		"untitled":             {tagged("a", "Ann", ""), []model.SoundHit{hit(0.99, sea)}, ""},
		"no ID, another name":  {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, sea)}, "c"},
		"no ID, longer name":   {tagged("", "Ann", "Fog"), []model.SoundHit{hit(0.99, rec("c", "Fog (live)"))}, ""},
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
		"shown is a sure one":    {tagged(nil), []model.SoundHit{hit(0.99, model.SoundRecording{ID: "b", Title: "Open Sea", Groups: [][]string{live}}), hit(0.82, rec("c", studio))}, ""},
		"no group known":         {tagged(nil), []model.SoundHit{hit(0.99, rec("b"))}, ""},
		"typed live":             {typed, heardLive, ""},
		"album says live":        {tagged(func(s *model.TaggedSound) { s.Album = "Live at the Hall" }), heardLive, ""},
		"album says unplugged":   {tagged(func(s *model.TaggedSound) { s.Album = "Unplugged" }), heardLive, ""},
		"album says in concert":  {tagged(func(s *model.TaggedSound) { s.Album = "Ann In Concert" }), heardLive, ""},
		"title says live":        {tagged(func(s *model.TaggedSound) { s.Title = "Fog (live)" }), []model.SoundHit{hit(0.99, model.SoundRecording{ID: "b", Title: "Fog (live)", Groups: [][]string{live}})}, ""},
		"live of its own name":   {tagged(nil), []model.SoundHit{hit(0.99, model.SoundRecording{ID: "b", Title: "Fog (live)", Groups: [][]string{live}})}, model.SoundLive},
		"live after a dash":      {tagged(nil), []model.SoundHit{hit(0.99, model.SoundRecording{ID: "b", Title: "Fog - Live at the Hall", Groups: [][]string{live}})}, model.SoundLive},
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

// Only a title that no recording of any hit could mean is hinted: another
// version, spelling or script of it is none, nor is another artist.
func TestOtherSoundByTitle(t *testing.T) {
	rec := func(title string, artists ...string) model.SoundRecording {
		return model.SoundRecording{ID: "b", Title: title, Artists: artists}
	}
	const symphony = "Symphony No. 5 in C minor, op. 67: I. Allegro con brio"
	for name, c := range map[string]struct {
		title string
		heard []model.SoundRecording
		hint  bool
	}{
		"composer and players": {symphony, []model.SoundRecording{rec(symphony, "Berliner Philharmoniker")}, false},
		"longer title":         {"Symphony No. 5: I. Allegro con brio", []model.SoundRecording{rec(symphony, "Ann")}, false},
		"other script":         {"Tchaikovsky: Waltz", []model.SoundRecording{rec("Чайковский: Вальс", "Ann")}, false},
		"transliterated":       {"Группа крови", []model.SoundRecording{rec("Gruppa krovi", "Ann")}, false},
		"kana":                 {"Sakura", []model.SoundRecording{rec("さくら", "Ann")}, false},
		"guest":                {"Fog feat. Bo", []model.SoundRecording{rec("Fog", "Ann")}, false},
		"album version":        {"Fog (album version)", []model.SoundRecording{rec("Fog", "Ann")}, false},
		"mono":                 {"Fog (mono)", []model.SoundRecording{rec("Fog (stereo)", "Ann")}, false},
		"single version":       {"Fog (single version)", []model.SoundRecording{rec("Fog (radio edit)", "Ann")}, false},
		"part":                 {"Pt. 1", []model.SoundRecording{rec("Part 1", "Ann")}, false},
		"and":                  {"Salt & Sand", []model.SoundRecording{rec("Salt and Sand", "Ann")}, false},
		"spelling":             {"Colour", []model.SoundRecording{rec("Color", "Ann")}, false},
		"nameless beside":      {"Gull", []model.SoundRecording{rec("Open Sea", "Ann"), {ID: "c"}}, false},
		"another song":         {"Gull", []model.SoundRecording{rec("Open Sea", "Cy")}, true},
		"swapped on an album":  {"Gull", []model.SoundRecording{rec("Open Sea", "Ann")}, true},
		"only the article":     {"The Gull", []model.SoundRecording{rec("The Open Sea", "Ann")}, true},
	} {
		for _, id := range []string{"a", ""} {
			tags := model.TaggedSound{RecordingID: id, Artist: "Ann", Title: c.title}
			_, off, ok := OtherSound(tags, []model.SoundHit{{Score: 0.99, Recordings: c.heard}})
			if ok != c.hint || off != model.SoundOther {
				t.Errorf("%s, ID %q: %v %q, want %v", name, id, ok, off, c.hint)
			}
		}
	}
}

// A live recording is also named in other languages.
func TestOtherSoundLiveWords(t *testing.T) {
	hits := []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{{ID: "b", Title: "Fog", Groups: [][]string{{model.KindLive}}}}}}
	for _, album := range []string{"En Vivo", "Ao Vivo", "Dal Vivo", "En Concert", "Im Konzert", "Das Konzert", "In Concert", "Unplugged"} {
		tags := model.TaggedSound{RecordingID: "a", Title: "Fog", Album: album}
		if _, off, ok := OtherSound(tags, hits); ok {
			t.Error(album, off)
		}
	}
}

// What a rule of scripts, placeholders and shared words has to tell apart.
func TestOtherSoundWords(t *testing.T) {
	for name, c := range map[string]struct {
		title, heard string
		hint         bool
	}{
		"cyrillic, live":       {"Группа крови (live)", "Gruppa krovi (live)", false},
		"kana, album version":  {"さくら (Album Version)", "Sakura", false},
		"kanji with a guest":   {"千本桜 feat. 初音ミク", "Senbonzakura", false},
		"cyrillic, remastered": {"Калинка (Remastered)", "Kalinka", false},
		"untitled heard":       {"Gull", "[untitled]", false},
		"unknown heard":        {"Gull", "[unknown]", false},
		"silence tagged":       {"[silence]", "Open Sea", false},
		"data track tagged":    {"[data track]", "Open Sea", false},
		"only fillers":         {"You & I", "Open Sea", false},
		"fillers heard":        {"Gull", "To Be with You", false},
		"one word, spaced":     {"Opensea", "Open Sea", false},
		"a letter":             {"Don't Speak", "Can't Stop", true},
		"an s":                 {"It's Raining", "She's Gone", true},
		"of":                   {"House of Cards", "Queen of Hearts", true},
		"inside a word":        {"Rain", "Night Train", true},
		"inside another":       {"One", "Telephone Call", true},
	} {
		tags := model.TaggedSound{RecordingID: "a", Artist: "Ann", Title: c.title}
		hits := []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{{ID: "b", Title: c.heard, Artists: []string{"Ann"}}}}}
		if _, _, ok := OtherSound(tags, hits); ok != c.hint {
			t.Errorf("%s: %v, want %v", name, ok, c.hint)
		}
	}
}

// A live hint shows the recording of the same name, not the first one.
func TestOtherSoundShown(t *testing.T) {
	live := [][]string{{model.KindLive}}
	hits := []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{
		{ID: "c", Title: "Intro", Artists: []string{"Ann"}, Groups: live},
		{ID: "b", Title: "Fog", Artists: []string{"Ann"}, Groups: live},
	}}}
	got, off, ok := OtherSound(model.TaggedSound{RecordingID: "a", Artist: "Ann", Title: "Fog"}, hits)
	if !ok || off != model.SoundLive || got.ID != "b" {
		t.Errorf("%q %q %v", got.ID, off, ok)
	}
}
