package checks

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
)

// ownPrefix starts the names of Kontor's own files, such as the mark of the
// library.
const ownPrefix = ".kontor-"

// litterExts are left behind by systems and programs: a move may leave them,
// but they do not belong to an album.
var litterExts = map[string]bool{".directory": true, ".db": true, ".ini": true, ".yml": true}

// Foreign lists the files that are neither music (as isMusic tells) nor of a
// kind that goes with it, such as pictures, lyrics and rip logs (S-04), by
// folder and name. Music Kontor cannot read (.dsf) is among them.
func Foreign(isMusic func(name string) bool, listings ...map[string][]model.File) []model.AlbumFile {
	var out []model.AlbumFile
	for _, listing := range listings {
		for folder, files := range listing {
			for _, f := range files {
				ext := strings.ToLower(filepath.Ext(f.Name))
				if isMusic(f.Name) || strings.HasPrefix(f.Name, ownPrefix) || leftoverExts[ext] && !litterExts[ext] {
					continue
				}
				out = append(out, model.AlbumFile{Folder: folder, File: f})
			}
		}
	}
	slices.SortFunc(out, func(a, b model.AlbumFile) int {
		return cmp.Or(strings.Compare(a.Folder, b.Folder), strings.Compare(a.Name, b.Name))
	})
	return out
}

// Branches sums up the folders right below one ("." for the top): how many
// albums and foreign files each holds at any depth, and whether it holds no
// file at all. bare gives the folders without music and their files.
func Branches(below string, albums []string, bare map[string]int, foreign []model.AlbumFile) []model.Branch {
	found := map[string]*model.Branch{}
	at := func(folder string) *model.Branch {
		rest := folder
		if below != "." {
			var ok bool
			if rest, ok = strings.CutPrefix(folder, below+"/"); !ok {
				return nil
			}
		}
		name, _, _ := strings.Cut(rest, "/")
		if name == "." {
			return nil
		}
		if found[name] == nil {
			found[name] = &model.Branch{Name: name, Folder: filepath.Join(below, name), Empty: true}
		}
		return found[name]
	}

	for _, folder := range albums {
		if b := at(folder); b != nil {
			b.Albums++
			b.Empty = false
		}
	}
	for folder, n := range bare {
		if b := at(folder); b != nil && n > 0 {
			b.Empty = false
		}
	}
	for _, f := range foreign {
		if b := at(f.Folder); b != nil {
			b.Foreign++
		}
	}

	out := make([]model.Branch, 0, len(found))
	for _, b := range found {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b model.Branch) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return out
}
