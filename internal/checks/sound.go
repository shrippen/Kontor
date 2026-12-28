package checks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// SureScore is how alike AcoustID's best result must be to speak against
	// the tags. The same recording in another encoding scores above it; between
	// the 0.8 that counts as known and it lie other masters and edits.
	SureScore = 0.95
	// alikeSpelling is the share of letter pairs from which two titles are
	// spellings of one: "Colour" and "Color" share two thirds.
	alikeSpelling = 0.6
)

// liveWords name a live recording.
const liveWords = `live|unplugged|in concert|en concert|en vivo|ao vivo|dal vivo|(im )?konzert`

var (
	// saysLive finds a live recording named in a title or a type.
	saysLive = regexp.MustCompile(`(?i)\b(` + liveWords + `)\b`)
	// version marks a title as a remaster or a live take of the same piece:
	// "Fog (2011 Remaster)", "Fog - Live at the Hall".
	version = regexp.MustCompile(`(?i)\s*([(\[][^()\[\]]*\b(remaster(ed)?|` + liveWords + `)\b[^()\[\]]*[)\]]` +
		`| - [^-()]*\b(remaster(ed)?|` + liveWords + `)\b[^-()]*$)`)
)

// nameless are the words of a title that do not name it: articles and what
// tells versions and parts apart.
var nameless = wordSet("the a an der die das ein eine le la les l el los las il lo i gli un une uno una de het " +
	"version mix remix mono stereo remaster remastered edit single album radio live acoustic instrumental " +
	"demo take original extended part pt vol volume feat ft featuring bonus track")

// scripts are those titles are told apart by.
var scripts = []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Han, unicode.Hiragana,
	unicode.Katakana, unicode.Hangul, unicode.Arabic, unicode.Hebrew, unicode.Thai, unicode.Armenian, unicode.Georgian,
	unicode.Devanagari}

// OtherSound returns the recording a file is heard as where that surely is not
// what its tags name, and how it differs; else false. hits are those AcoustID
// knows well enough, the most alike first.
//
//	tagged recording ID among the hits  ─► nothing
//	no title of the hits could be meant ─► other
//	same title and artist, but live against not ─► live, studio
func OtherSound(tags model.TaggedSound, hits []model.SoundHit) (model.SoundRecording, model.SoundOff, bool) {
	none := model.SoundRecording{}
	if len(hits) == 0 || hits[0].Score < SureScore || nameKey(tags.Title) == "" {
		return none, model.SoundOther, false
	}
	heard, shown := firstNamed(hits[0])
	if !shown {
		return none, model.SoundOther, false
	}
	possible, same := false, false
	for _, hit := range hits {
		for _, r := range hit.Recordings {
			if tags.RecordingID != "" && r.ID == tags.RecordingID {
				return none, model.SoundOther, false
			}
			possible = possible || mayMean(tags.Title, r.Title)
			same = same || sameRecording(tags, r)
		}
	}
	if !possible {
		return heard, model.SoundOther, true
	}
	if off := liveness(tags, hits); same && off != model.SoundOther {
		return heard, off, true
	}
	return none, model.SoundOther, false
}

// firstNamed is the first recording of a hit with a name: one without says nothing
// that could be shown.
func firstNamed(hit model.SoundHit) (model.SoundRecording, bool) {
	for _, r := range hit.Recordings {
		if r.Title != "" {
			return r, true
		}
	}
	return model.SoundRecording{}, false
}

// sureGroups counts the release groups of the recordings of the sure hits:
// all, those of a live kind, and those of no secondary kind.
func sureGroups(hits []model.SoundHit) (all, live, plain int) {
	var groups [][]string
	for _, hit := range hits {
		if hit.Score < SureScore {
			continue
		}
		for _, r := range hit.Recordings {
			groups = append(groups, r.Groups...)
		}
	}

	for _, secondary := range groups {
		if slices.Contains(secondary, model.KindLive) {
			live++
		} else if len(secondary) == 0 {
			plain++
		}
	}
	return len(groups), live, plain
}

// liveness says whether a file of the right name is a live recording where
// nothing tagged says so, or the other way round; else SoundOther. It takes a
// recording ID, and release groups that all say the same.
func liveness(tags model.TaggedSound, hits []model.SoundHit) model.SoundOff {
	if tags.RecordingID == "" {
		return model.SoundOther
	}
	groups, live, plain := sureGroups(hits)

	// Only the type of the album claims a live recording: "Live and Let Die"
	// is none.
	typed := saysLive.MatchString(strings.Join(tags.ReleaseType, " "))
	switch {
	case groups == 0:
		return model.SoundOther
	case live == groups && !typed && !saysLive.MatchString(tags.Album) && !saysLive.MatchString(tags.Title):
		return model.SoundLive
	case plain == groups && typed:
		return model.SoundStudio
	}
	return model.SoundOther
}

// mayMean says whether a title could name a recording of this name, whatever
// the version, spelling or script:
//
//	"Fog (mono)" ~ "Fog", "No. 5: Allegro" ~ "No. 5 in C: Allegro",
//	"Colour" ~ "Color", "Gruppa krovi" ~ "Группа крови"; "Gull" !~ "Open Sea"
func mayMean(title, heard string) bool {
	ours, theirs := wrkit.FoldedKey(title), wrkit.FoldedKey(heard)
	if theirs == "" || strings.Contains(ours, theirs) || strings.Contains(theirs, ours) {
		return true
	}
	if otherScripts(title, heard) {
		return true
	}

	// A title of numbers and versions alone names nothing to tell apart.
	left, right := titleWords(title), titleWords(heard)
	if len(left) == 0 || len(right) == 0 {
		return true
	}
	shared := func(word string) bool { return slices.Contains(right, word) }
	return slices.ContainsFunc(left, shared) || wrkit.LikePairs(ours, theirs) >= alikeSpelling
}

// titleWords are the folded words that name a title.
func titleWords(title string) []string {
	var out []string
	for _, word := range nameWords(title) {
		key := wrkit.FoldedKey(word)
		if !nameless[key] && strings.IndexFunc(key, unicode.IsLetter) >= 0 {
			out = append(out, key)
		}
	}
	return out
}

// otherScripts says whether both titles have letters, but of no script they
// share.
func otherScripts(a, b string) bool {
	written := func(text string, script *unicode.RangeTable) bool {
		return strings.IndexFunc(text, func(r rune) bool { return unicode.Is(script, r) }) >= 0
	}
	inA, inB := false, false
	for _, script := range scripts {
		x, y := written(a, script), written(b, script)
		if x && y {
			return false
		}
		inA, inB = inA || x, inB || y
	}
	return inA && inB
}

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.Fields(words) {
		out[word] = true
	}
	return out
}

// sameRecording says whether the tags name this recording: title and artist.
func sameRecording(tags model.TaggedSound, r model.SoundRecording) bool {
	return nameKey(tags.Title) == nameKey(r.Title) && sameArtist(tags.Artist, r.Artists)
}

// nameKey is what titles of the same piece share: guests, remasters and live
// takes aside.
func nameKey(title string) string {
	return wrkit.FoldedKey(version.ReplaceAllString(wrkit.BareTitle(title), ""))
}

// sameArtist is lenient: one of the heard names in the tag, or the tag in one
// of them. Where either names nobody, they may be the same.
func sameArtist(tag string, heard []string) bool {
	want := wrkit.FoldedKey(tag)
	if want == "" || len(heard) == 0 {
		return true
	}
	for _, name := range heard {
		key := wrkit.FoldedKey(name)
		if strings.Contains(want, key) || strings.Contains(key, want) {
			return true
		}
	}
	return false
}

// SoundHints names each album still in the catalogue with tracks heard as
// something else (#290). heard is by folder.
func SoundHints(heard map[string][]model.Misheard, cards []model.Card) []model.Hint {
	var out []model.Hint
	for _, c := range cards {
		if tracks := heard[c.Folder]; len(tracks) > 0 {
			out = append(out, model.Hint{Kind: model.HintSound, Card: c, Heard: tracks})
		}
	}
	return out
}
