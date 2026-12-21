package wrkit

import (
	"encoding/json"

	"go.senan.xyz/wrtag"
	"go.senan.xyz/wrtag/musicbrainz"

	"kontor/internal/model"
)

// Similarity scores a folder's tags, in playing order, against a release
// with wrtag's DiffRelease: 100 when they agree, less for each letter
// that differs. A field empty on either side counts for nothing; so does
// a release without the service's answer.
func Similarity(files []model.Tags, release model.Release) float64 {
	var rel musicbrainz.Release
	if len(files) == 0 || json.Unmarshal(release.Source, &rel) != nil || len(rel.Media) == 0 {
		return 0
	}

	var tracks []musicbrainz.Track
	for i := range rel.Media {
		audio, _ := audioTracks(&rel.Media[i])
		tracks = append(tracks, audio...)
	}

	tagFiles := make([]map[string][]string, len(files))
	for i, tags := range files {
		tagFiles[i] = tags
	}
	score, _ := wrtag.DiffRelease(nil, &rel, tracks, tagFiles)
	return score
}
