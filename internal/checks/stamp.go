package checks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"kontor/internal/model"
)

// Stamp changes with every file and tag of the album, not with the order of
// its tracks: the catalogue has them by number ("2", "10"), the folder by name
// ("10.flac", "2.flac").
func Stamp(entry model.Entry) string {
	tracks := slices.SortedFunc(slices.Values(entry.Tracks), func(a, b model.TrackRow) int { return strings.Compare(a.Name, b.Name) })
	hash := sha256.New()
	for _, track := range tracks {
		names := slices.Sorted(maps.Keys(track.Tags))
		_ = json.NewEncoder(hash).Encode([]any{track.Name, track.Problem, len(names)})
		for _, name := range names {
			_ = json.NewEncoder(hash).Encode([]any{name, track.Tags[name]})
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}
