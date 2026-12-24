package plan

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"kontor/internal/model"
)

var (
	errPlace = errors.New("the book lies in that folder already; a name of the m4b alone is not changed")
	errHalf  = errors.New("a file Kontor left half written lies with the book")
)

// Relocation is a book of the library and the folder it belongs into.
type Relocation struct {
	Title    string
	From, To string // folders of the library
	Held     []Held // every file of From, subfolders included, whatever it is
	// M4B is the file of Held that gets the name Name, "" for none: only a
	// book that is one m4b is named by the rules.
	M4B, Name string
}

// Move puts a book into another folder of its library, each file under the
// same name but for its m4b:
//
//	library/Ann/[Fog]/{x.m4b,desc.txt,CD1/1.pdf} ─► library/Ann/Fog/{Fog.m4b,desc.txt,CD1/1.pdf}
//
// The old folder may lie in the new one, not the other way round. Reverse
// brings all back.
func Move(book Relocation) (model.Change, error) {
	from, to := path.Clean(book.From), path.Clean(book.To)
	if from == to {
		return model.Change{}, errPlace
	}
	if err := movable(book, from, to); err != nil {
		return model.Change{}, err
	}

	out := model.Change{Kind: model.ChangeMove, Title: book.Title, Folder: to, Replaces: from, State: model.StatePlanned}
	taken := map[string]bool{}
	for _, held := range book.Held {
		name := held.Name
		if name == book.M4B {
			name = path.Join(path.Dir(name), path.Base(book.Name))
		}
		target := path.Join(to, name)

		// Without case, as a file system may treat both as one. In the old
		// folder it could meet a file that is still to go.
		key := strings.ToLower(target)
		if taken[key] || !filepath.IsLocal(held.Name) || within(from, target) {
			return model.Change{}, fmt.Errorf("%w: no place for %q in %q", ErrPlan, held.Name, to)
		}
		taken[key] = true
		out.Steps = append(out.Steps, model.Step{
			Kind:    model.StepMove,
			From:    model.Place{Root: model.RootLibrary, Rel: path.Join(from, held.Name)},
			To:      model.Place{Root: model.RootLibrary, Rel: target},
			FromSum: held.Sum,
		})
	}
	return out, nil
}

// movable refuses a book whose folders or m4b are not as Relocation says.
func movable(book Relocation, from, to string) error {
	if !filepath.IsLocal(from) || !filepath.IsLocal(to) || from == "." || within(from, to) || to == "." {
		return fmt.Errorf("%w: from %q to %q", ErrPlan, book.From, book.To)
	}
	if len(book.Held) == 0 {
		return fmt.Errorf("%w: no files in %q", ErrPlan, from)
	}
	// Other steps take such a name for their own, and remove the file.
	half := func(held Held) bool { return strings.HasPrefix(path.Base(held.Name), model.OwnPrefix) }
	if i := slices.IndexFunc(book.Held, half); i >= 0 {
		return fmt.Errorf("%w: %q", errHalf, book.Held[i].Name)
	}
	if book.M4B == "" {
		return nil
	}
	there := slices.ContainsFunc(book.Held, func(held Held) bool { return held.Name == book.M4B })
	if !there || path.Ext(book.Name) != bookExt {
		return fmt.Errorf("%w: %q cannot be named %q", ErrPlan, book.M4B, book.Name)
	}
	return nil
}

// within says whether a path is a folder or lies in it.
func within(folder, name string) bool { return strings.HasPrefix(name+"/", folder+"/") }
