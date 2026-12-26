package checks

import (
	"slices"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Which loudness tags a track needs; Opus has its own (RFC 7845).
var (
	gainTags  = []string{model.TagTrackGain, model.TagTrackPeak, model.TagAlbumGain, model.TagAlbumPeak}
	r128Tags  = []string{model.TagTrackGainR128, model.TagAlbumGainR128}
	albumTags = []string{model.TagAlbumGain, model.TagAlbumPeak, model.TagAlbumGainR128}
)

// Values are the loudness values a track is to have.
type Values int

const (
	WithAlbum Values = iota // its own and those of its album
	TrackOnly               // the album cannot have any: a file of it cannot be read
)

// Lacks says whether some track of an album lacks a value it can get. Those
// named in none were measured and cannot get any.
func Lacks(tracks []model.TrackRow, none map[string]model.NoValue, want Values) bool {
	return slices.ContainsFunc(tracks, func(row model.TrackRow) bool {
		track := row.Track
		track.Place.Rel = row.Name // the catalogue keeps the name alone
		_, known := none[row.Name]
		return !known && lacksLoudness(track, want)
	})
}

// lacksLoudness says whether a track can take loudness tags and misses one of
// those wanted. One that cannot be read is not judged.
func lacksLoudness(track model.Track, want Values) bool {
	if track.Problem != "" || !model.TakesLoudness(track.Place.Rel) {
		return false
	}
	need := gainTags
	if track.Audio.Codec == model.CodecOpus {
		need = r128Tags
	}
	for _, name := range need {
		if want == TrackOnly && slices.Contains(albumTags, name) {
			continue
		}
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
