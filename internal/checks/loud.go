package checks

import (
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Which loudness tags a track needs; Opus has its own (RFC 7845).
var (
	gainTags = []string{model.TagTrackGain, model.TagTrackPeak, model.TagAlbumGain, model.TagAlbumPeak}
	r128Tags = []string{model.TagTrackGainR128, model.TagAlbumGainR128}
)

// lacksLoudness says whether a track can take loudness tags and misses one of
// its own or of its album. One that cannot be read is not judged.
func lacksLoudness(track model.Track) bool {
	if track.Problem != "" || !model.TakesLoudness(track.Place.Rel) {
		return false
	}
	need := gainTags
	if track.Audio.Codec == model.CodecOpus {
		need = r128Tags
	}
	for _, name := range need {
		if wrkit.Get(track.Tags, name) == "" {
			return true
		}
	}
	return false
}

// LoudHints names each album whose folder is among those that lack loudness
// tags (Z-04).
func LoudHints(loudless []string, cards []model.Card) []model.Hint {
	lack := make(map[string]bool, len(loudless))
	for _, folder := range loudless {
		lack[folder] = true
	}
	var out []model.Hint
	for _, c := range cards {
		if lack[c.Folder] {
			out = append(out, model.Hint{Kind: model.HintLoudness, Card: c})
		}
	}
	return out
}
