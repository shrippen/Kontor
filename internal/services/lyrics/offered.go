package lyrics

import (
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// queryOf is what a search asks about a track, to the millisecond the
// catalogue keeps.
func queryOf(album model.Album, track model.TrackRow) model.LyricQuery {
	return model.LyricQuery{Artist: track.Artist, Title: track.Title, Album: album.Title,
		Length: track.Length.Truncate(time.Millisecond)}
}

// offered says whether a find may be shown and written: its track has no file
// of lyrics, is not instrumental and is still what was searched for, not
// another title under the same file name.
func offered(asked model.LyricQuery, track model.TrackRow, find repos.Find, marked bool, sides []model.LyricFile) bool {
	_, side := checks.Sidecar(track.Name, sides)
	return !side && !marked && track.Lyrics != model.LyricsInstrumental && find.Asked == asked
}

// stampOf tells the texts of an album apart: each track's name with the stamp
// of its text.
func stampOf(chosen map[string]string) string {
	var said []string
	for _, name := range slices.Sorted(maps.Keys(chosen)) {
		said = append(said, name, chosen[name])
	}
	return model.ContentSum(strings.Join(said, "\n"))
}
