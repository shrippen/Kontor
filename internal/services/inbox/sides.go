package inbox

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Lyrics come along per track, cue sheets and logs per album (E-14).
var (
	lyricExts = map[string]bool{".lrc": true, ".elrc": true}
	albumExts = map[string]bool{".cue": true, ".log": true}
	coverExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}
)

// coverNames are the names of a cover file, best first (A-15).
var coverNames = []string{"cover", "folder", "front"}

// coverStem is the name the cover gets in the library (E-18).
const coverStem = "cover"

// sideFile is a file of the folder that comes along, and where it goes.
type sideFile struct {
	file model.File // its name is relative to the inbox folder
	to   string     // below the library
}

// withSides picks the files among others that come along with the tracks
// (lyrics next to their track, cue and log, one cover) and says where
// each goes. Only files next to a track count, so the folder and its
// disc folders, not "Scans". A target taken already (by a track or an
// earlier file) leaves its file behind.
//
//	01 x.flac -> Album/01.01 - X.flac    01 x.lrc -> Album/01.01 - X.lrc
//	Folder.JPG -> Album/cover.jpg        rip.log  -> Album/rip.log
func withSides(wishes []plan.Wish, others []model.File, folder string) (come []sideFile, left []model.File) {
	album := path.Dir(wishes[0].Path)
	taken := map[string]bool{}
	byKey := map[string]plan.Wish{}
	dirs := map[string]bool{".": true}
	for _, wish := range wishes {
		taken[strings.ToLower(wish.Path)] = true
		name, err := filepath.Rel(filepath.FromSlash(folder), filepath.FromSlash(wish.Track.Place.Rel))
		if err != nil {
			continue
		}
		name = filepath.ToSlash(name)
		byKey[wrkit.NameKey(name)] = wish
		dirs[path.Dir(name)] = true
	}

	take := func(file model.File, to string) bool {
		if taken[strings.ToLower(to)] {
			return false
		}
		taken[strings.ToLower(to)] = true
		come = append(come, sideFile{file: file, to: to})
		return true
	}

	cover, hasCover := bestCover(others, dirs)
	for _, file := range others {
		ext := strings.ToLower(path.Ext(file.Name))
		switch {
		case !dirs[path.Dir(filepath.ToSlash(file.Name))]:
		case strings.HasPrefix(path.Base(filepath.ToSlash(file.Name)), "."): // AppleDouble "._album.cue"
		case lyricExts[ext]:
			wish, ok := byKey[wrkit.NameKey(filepath.ToSlash(file.Name))]
			if ok && take(file, strings.TrimSuffix(wish.Path, path.Ext(wish.Path))+ext) {
				continue
			}
		case albumExts[ext]:
			if take(file, path.Join(album, path.Base(filepath.ToSlash(file.Name)))) {
				continue
			}
		case hasCover && file.Name == cover.Name:
			if take(file, path.Join(album, coverStem+ext)) {
				continue
			}
		}
		left = append(left, file)
	}
	return come, left
}

// hasCover tells whether one of the files becomes the cover of the album.
func hasCover(come []sideFile) bool {
	for _, side := range come {
		ext := path.Ext(side.to)
		if coverExts[ext] && strings.TrimSuffix(path.Base(side.to), ext) == coverStem {
			return true
		}
	}
	return false
}

// bestCover finds the picture that becomes the cover: by name in the order
// of coverNames, in the folder itself before a disc folder.
func bestCover(others []model.File, dirs map[string]bool) (model.File, bool) {
	var best model.File
	bestRank, bestDepth := len(coverNames), 0
	for _, file := range others {
		name := filepath.ToSlash(file.Name)
		if !coverExts[strings.ToLower(path.Ext(name))] || !dirs[path.Dir(name)] {
			continue
		}
		rank := slices.Index(coverNames, strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name))))
		depth := strings.Count(name, "/")
		if rank < 0 || rank > bestRank || (rank == bestRank && depth >= bestDepth) {
			continue
		}
		best, bestRank, bestDepth = file, rank, depth
	}
	return best, bestRank < len(coverNames)
}
