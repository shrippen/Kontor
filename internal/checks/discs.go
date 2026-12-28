package checks

import (
	"path"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// named is a folder without its disc, in a form to compare: "ann" and "fog" for
// "Ann/Fog (Disc 2)", "ann/fog" and "" for "Ann/Fog/CD1".
type named struct{ in, name string }

func albumOf(folder string) named {
	folder = model.AnyCaseForm(folder)
	return named{in: path.Dir(folder), name: wrkit.FolderAlbum(path.Base(folder))}
}

// Discs are the albums a shut folder may be another disc of.
type Discs struct {
	of   map[named]bool
	near map[string]bool // the folders one lies right in
}

// DiscsOf finds them by the names of the folders.
func DiscsOf(shut model.Shut) Discs {
	out := Discs{of: map[named]bool{}, near: map[string]bool{}}
	for _, folder := range shut.Told() {
		one := albumOf(folder)
		out.of[one], out.near[one.in] = true, true
	}
	return out
}

// May says whether one of them may be a disc of the album in a folder.
//
//	Ann/Fog            Ann/Fog/CD2, Ann/Fog (CD 2)
//	Ann/Fog/CD1        Ann/Fog/CD2, Ann/Fog/Extra
//	Ann/Fog (Disc 1)   Ann/Fog (Disc 2)
func (d Discs) May(folder string) bool {
	own := albumOf(folder)
	return d.of[own] || d.of[named{in: model.AnyCaseForm(folder)}] || own.name == "" && d.near[own.in]
}

// IsDisc says whether a folder is a disc of an album by its whole name:
// "CD1", "Disc Two".
func IsDisc(name string) bool { return wrkit.FolderAlbum(name) == "" }

// DiscOf is the disc a track names, 0 if it names none.
func DiscOf(tags model.Tags) int {
	if wrkit.Get(tags, model.TagDisc) == "" {
		return 0
	}
	return wrkit.Number(tags, model.TagDisc)
}
