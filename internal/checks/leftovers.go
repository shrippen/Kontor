package checks

import (
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// leftoverExts are what a move leaves behind: lyrics (model.LyricExts),
// pictures, notes, rip logs. A file of any other kind may be music Kontor cannot read
// (.dsf, .mka), so its folder is never proposed.
var leftoverExts = withLyrics(map[string]bool{
	".nfo": true, ".log": true, ".cue": true,
	".m3u": true, ".m3u8": true, ".pdf": true, ".yml": true, ".directory": true, ".db": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".bmp": true,
	".sfv": true, ".md5": true, ".accurip": true, ".ini": true,
})

func withLyrics(exts map[string]bool) map[string]bool {
	for _, ext := range model.LyricExts {
		exts[ext] = true
	}
	return exts
}

// Leftovers counts what is left of moved albums: the files of folders
// without music that are neither in nor above an album, under the topmost
// folder above no album. "Ann/Old/Scans" counts for "Ann/Old"; "Ann/Fog/Scans"
// and "Ann" (artist.jpg) belong to the album Ann/Fog. A folder with a file
// of unknown kind keeps its whole topmost folder out, as does a hidden
// folder, which bare holds as nil: its content is not known. An empty
// folder (an empty list) counts with 0 files.
func Leftovers(albums []string, bare map[string][]model.File) map[string]int {
	above, in := map[string]bool{}, map[string]bool{}
	for _, folder := range albums {
		in[folder] = true
		for d := filepath.Dir(folder); d != "."; d = filepath.Dir(d) {
			above[d] = true
		}
	}

	rest, unsure := map[string]int{}, map[string]bool{}
	for folder, list := range bare {
		if folder == "." || above[folder] || below(in, folder) {
			continue
		}
		top := folder
		for d := filepath.Dir(top); d != "." && !above[d]; d = filepath.Dir(d) {
			top = d
		}
		rest[top] += len(list)
		if list == nil || !onlyLeftovers(list) {
			unsure[top] = true
		}
	}
	for top := range unsure {
		delete(rest, top)
	}
	return rest
}

// below says whether a folder lies below one of the given folders.
func below(in map[string]bool, folder string) bool {
	for d := filepath.Dir(folder); d != "."; d = filepath.Dir(d) {
		if in[d] {
			return true
		}
	}
	return false
}

// onlyLeftovers says whether every file is of a kind a move leaves behind.
func onlyLeftovers(list []model.File) bool {
	for _, file := range list {
		if !leftoverExts[strings.ToLower(filepath.Ext(file.Name))] {
			return false
		}
	}
	return true
}

// Bare proposes each leftover folder for the trash (L-09, S-04), but none
// that holds an album the catalogue got after the scan, e.g. by an import.
func Bare(rest map[string]int, albums []string) []model.Hint {
	holds := map[string]bool{}
	for _, folder := range albums {
		for d := folder; d != "."; d = filepath.Dir(d) {
			holds[d] = true
		}
	}

	out := make([]model.Hint, 0, len(rest))
	for folder, n := range rest {
		if holds[folder] {
			continue
		}
		out = append(out, model.Hint{Kind: model.HintBare, Card: model.Card{Folder: folder}, Files: n})
	}
	return out
}
