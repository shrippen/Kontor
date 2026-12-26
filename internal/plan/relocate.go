package plan

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// Shift is a file of the music and where it belongs, both below the library.
type Shift struct {
	From, To string
	Sum      string // hash of the file
}

// Relocate moves the files of an album by the path rules (S-03). from is the
// folder of the album, to the one it gets; they are the same when only names
// change. A file from outside from comes along, e.g. the picture of the
// artist:
//
//	Ann/Fog/{1.flac,1.lrc,cue} ─► Ann/[2001] Fog/{01 - One.flac,01 - One.lrc,cue}
//	Ann/artist.jpg             ─► Anne/artist.jpg
//
// The new folder must not lie in the old one. Reverse brings all back.
func Relocate(title, from, to string, files []Shift) (model.Change, error) {
	from, to = path.Clean(from), path.Clean(to)
	switch {
	case !filepath.IsLocal(from) || !filepath.IsLocal(to) || from == "." || to == ".":
		return model.Change{}, fmt.Errorf("%w: from %q to %q", ErrPlan, from, to)
	case from != to && within(from, to), len(files) == 0:
		return model.Change{}, fmt.Errorf("%w: nothing to move from %q to %q", ErrPlan, from, to)
	}

	out := model.Change{Kind: model.ChangeMove, Title: title, Folder: to, Replaces: from, State: model.StatePlanned}
	taken := map[string]bool{}
	for _, file := range files {
		// Without case, as a file system may treat both as one.
		key := strings.ToLower(file.To)
		half := strings.HasPrefix(path.Base(file.From), model.OwnPrefix)
		if half || taken[key] || file.From == file.To || !filepath.IsLocal(file.From) || !filepath.IsLocal(file.To) {
			return model.Change{}, fmt.Errorf("%w: no place for %q at %q", ErrPlan, file.From, file.To)
		}
		taken[key] = true

		out.Steps = append(out.Steps, model.Step{
			Kind:    model.StepMove,
			From:    model.Place{Root: model.RootLibrary, Rel: file.From},
			To:      model.Place{Root: model.RootLibrary, Rel: file.To},
			FromSum: file.Sum,
		})
	}
	return out, nil
}
