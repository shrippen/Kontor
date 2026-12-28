package checks

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// SureScore is how alike AcoustID's best result must be to speak against
	// the tags. The same recording in another encoding scores above it; between
	// the 0.8 that counts as known and it lie other masters and edits.
	SureScore = 0.95
	// lengthOff is how much the length of a file without a recording ID must
	// differ from each heard recording to be another one: fade-outs and
	// silence at the ends differ by less.
	lengthOff = 15 * time.Second
)

// remaster marks a title as another master of the same recording:
// "Fog (2011 Remaster)", "Fog - Remastered".
var remaster = regexp.MustCompile(`(?i)\s*([(\[][^()\[\]]*remaster[^()\[\]]*[)\]]| - [^-()]*remaster[^-()]*$)`)

// saysLive finds a live recording named in a title or a type.
var saysLive = regexp.MustCompile(`(?i)\b(live|unplugged|in concert)\b`)

// OtherSound returns the recording a file is heard as where that surely is not
// what its tags name, and how it differs; else false. hits are those AcoustID
// knows well enough, the most alike first.
//
//	tags name a recording ID ─► not among the hits, and
//	                             none has title and artist     ─► other
//	                             one has, but live against not ─► live, studio
//	tags name none           ─► title AND length differ from all ─► other
func OtherSound(tags model.TaggedSound, hits []model.SoundHit) (model.SoundRecording, model.SoundOff, bool) {
	none := model.SoundRecording{}
	if len(hits) == 0 || hits[0].Score < SureScore || nameKey(tags.Title) == "" {
		return none, model.SoundOther, false
	}
	// One without a name says nothing that could be shown.
	var heard model.SoundRecording
	for _, r := range hits[0].Recordings {
		if r.Title != "" {
			heard = r
			break
		}
	}
	if heard.ID == "" {
		return none, model.SoundOther, false
	}
	named := false
	for _, hit := range hits {
		for _, r := range hit.Recordings {
			if tags.RecordingID != "" && r.ID == tags.RecordingID {
				return none, model.SoundOther, false
			}
			named = named || mayBe(tags, r)
		}
	}
	if !named {
		return heard, model.SoundOther, true
	}
	if off := liveness(tags, hits); off != model.SoundOther {
		return heard, off, true
	}
	return none, model.SoundOther, false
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

// mayBe says whether the tags may name this recording by its name. Recordings
// merged at MusicBrainz keep their name under another ID.
func mayBe(tags model.TaggedSound, r model.SoundRecording) bool {
	title, heard := nameKey(tags.Title), nameKey(r.Title)
	if tags.RecordingID != "" {
		return title == heard && sameArtist(tags.Artist, r.Artists)
	}
	if heard == "" || strings.Contains(title, heard) || strings.Contains(heard, title) {
		return true
	}
	return r.Length == 0 || (r.Length-tags.Length).Abs() <= lengthOff
}

// nameKey is what titles of the same recording share: guests and remasters
// aside.
func nameKey(title string) string {
	return wrkit.FoldedKey(remaster.ReplaceAllString(wrkit.BareTitle(title), ""))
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
