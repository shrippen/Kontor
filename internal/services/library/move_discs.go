package library

import (
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Where the rules name disc folders of their own, a folder of the album may
// get another one below the new folder. All in it goes along:
//
//	Cy/Old/{CD1/{1.flac,cover.jpg}, CD2/2.flac}
//	  ─► Cy/Big/{Disc 01/{01.flac,cover.jpg}, Disc 02/01.flac}
//
// What Kontor knows of a folder goes to each folder its tracks go to (package
// repos). That must be told apart again by an undo.

// discMoves are the folders of an album that go as one into another one below the
// new folder: "CD1" → "Disc 01".
type discMoves map[string]string

// of is where a file goes that is no track and no lyrics of one, from the
// folder in of the album.
func (d discMoves) of(in, name string) string {
	to, moves := d[in]
	if !moves {
		return name
	}
	if in == "." {
		return path.Join(to, name)
	}
	return path.Join(to, strings.TrimPrefix(name, in+"/"))
}

// folderOf is the folder of the album a file lies in or below, "." for none
// but the folder itself.
func (a AlbumMove) folderOf(name string) string {
	for up := path.Dir(name); up != "."; up = path.Dir(up) {
		if slices.Contains(a.folders, path.Join(a.Folder, up)) {
			return up
		}
	}
	return "."
}

// discDirs leaves the album out where two of its folders would become one, or
// a file of a folder whose tracks part has no one place to go to.
func discDirs(move AlbumMove, names, stems map[string]string, found []model.File) (discMoves, error) {
	goes := map[string]map[string]bool{} // folder of the album → those its tracks go to
	for rel, to := range names {
		in := path.Dir(rel)
		if goes[in] == nil {
			goes[in] = map[string]bool{}
		}
		goes[in][path.Dir(to)] = true
	}

	out, taken := discMoves{}, map[string]bool{}
	for _, in := range slices.Sorted(maps.Keys(goes)) {
		into := slices.Sorted(maps.Keys(goes[in]))
		for _, to := range into {
			folder := path.Join(move.To, to)
			other := folder != path.Join(move.Folder, in) && slices.Contains(move.folders, folder)
			if taken[model.AnyCaseForm(to)] || other {
				return nil, &leftOut{why: skipMerged, other: in}
			}
			taken[model.AnyCaseForm(to)] = true
		}

		if len(into) == 1 {
			if into[0] != in {
				out[in] = into[0]
			}
			continue
		}
		// Tracks that stay would lose what Kontor knows to those that go.
		if move.To == move.Folder && slices.Contains(into, in) {
			return nil, &leftOut{why: skipDivided, other: path.Join(move.Folder, in)}
		}
		if name := homeless(move, in, names, stems, found); name != "" {
			return nil, &leftOut{why: skipDivided, other: name}
		}
	}
	return out, nil
}

// homeless is a file of a folder that is neither a track nor lyrics of one, or
// "". Hidden files do not count.
func homeless(move AlbumMove, in string, names, stems map[string]string, found []model.File) string {
	for _, file := range found {
		_, track := names[file.Name]
		_, ofTrack := stems[stemOf(file.Name)]
		lyrics := checks.IsLyric(file.Name) && ofTrack
		hidden := strings.HasPrefix(file.Name, ".") || strings.Contains(file.Name, "/.")
		if !track && !lyrics && !hidden && move.folderOf(file.Name) == in {
			return file.Name
		}
	}
	return ""
}
