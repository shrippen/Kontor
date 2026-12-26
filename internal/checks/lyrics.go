package checks

import (
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
)

// Sidecar is the file of lyrics Navidrome shows for a track: the one with its
// name whose kind it prefers (A-15).
//
//	01 Fog.flac ─► 01 Fog.elrc before 01 Fog.lrc before 01 Fog.txt
func Sidecar(track string, files []model.LyricFile) (model.LyricFile, bool) {
	best, rank := model.LyricFile{}, len(model.LyricExts)
	for _, file := range files {
		if r := LyricRank(file.Name); r >= 0 && r < rank && key(file.Name) == key(track) {
			best, rank = file, r
		}
	}
	return best, rank < len(model.LyricExts)
}

// LyricRank is the place of a file of lyrics in model.LyricExts, or -1.
func LyricRank(name string) int {
	return slices.Index(model.LyricExts, strings.ToLower(path.Ext(name)))
}

// sidecarKind says what a file of lyrics holds. One whose text is not at hand
// counts as plain: it is there.
func sidecarKind(file model.LyricFile) model.LyricsKind {
	ext := strings.ToLower(path.Ext(file.Name))
	switch {
	case instrumental(file.Text):
		return model.LyricsInstrumental
	case ext == model.ExtTTML || ext == model.ExtSRT || timed.MatchString(file.Text):
		return model.LyricsSynced
	default:
		return model.LyricsPlain
	}
}

// ofTracks are the files of lyrics that bear the name of a track.
func ofTracks(folder model.Folder) (out []model.LyricFile) {
	tracks := map[string]bool{}
	for _, track := range folder.Tracks {
		tracks[key(path.Base(track.Place.Rel))] = true
	}
	for _, file := range folder.Lyrics {
		if tracks[key(file.Name)] {
			out = append(out, file)
		}
	}
	return out
}
