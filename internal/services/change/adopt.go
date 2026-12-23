package change

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// lookLimit is how long adopt waits for the folder of another library: a
// share that is away may never answer.
const lookLimit = 5 * time.Second

// sight is what adopt sees of another library.
type sight struct {
	name  string
	known string // the mark stored for its name
	mark  string // the mark in its folder
	same  bool   // its folder is that of the library to adopt
	err   error  // its folder cannot be read: mark and same are not known
}

// Adopt makes the folder that is there now the known one of a library: once
// for a library with a name, for the music if it is empty, or when the mark
// got lost. A library that had files and is empty now is an empty mount point.
//
// A mark belongs to one name. With new names in kontor.yaml it moves:
//
//	folder  mark  known as   kontor.yaml    after adopt of both
//	A       a     books      novels ─► A    novels: a
//	B       –                books  ─► B    books: a new one, b
//
// A folder two names lead to is refused: two services would work on the same
// files. So is one with a change that is not over, which only the library it
// began in can end.
func (l Libraries) Adopt(name string) error {
	s := l[name]
	unlock, err := s.writer.Lock()
	if err != nil {
		return err
	}
	defer unlock()

	found, err := s.writer.Mark()
	if err != nil {
		return err
	}
	known, err := s.marks.Get()
	if err != nil {
		return err
	}
	others, err := l.look(name)
	if err != nil {
		return err
	}
	mark, err := s.markFor(found, known, others)
	if err != nil {
		return err
	}
	if err := l.ended(name, mark, known); err != nil {
		return err
	}
	if found == "" {
		return s.mark(mark)
	}
	return s.marks.Set(mark)
}

// look reads what the other libraries have and know. Their folders are only
// read; one that cannot be is told in its sight.
func (l Libraries) look(name string) ([]sight, error) {
	var out []sight
	for other, service := range l {
		if other == name {
			continue
		}
		known, err := service.marks.Get()
		if err != nil {
			return nil, err
		}

		seen := make(chan sight, 1)
		go func() {
			same, err := scan.SameLibrary(service.folders, l[name].folders)
			if err != nil {
				seen <- sight{err: err}
				return
			}
			mark, err := service.writer.Mark()
			seen <- sight{mark: mark, same: same, err: err}
		}()
		var saw sight
		select {
		case saw = <-seen:
		case <-time.After(lookLimit):
			saw.err = errors.New("its folder does not answer")
		}
		saw.name, saw.known = other, known
		out = append(out, saw)
	}
	return out, nil
}

// markFor is the mark the folder is to be known by: the one found in it, the
// known one if that got lost, else a new one.
func (s *Service) markFor(found, known string, others []sight) (string, error) {
	mark := found
	// Where another folder has the known mark, it is not lost: that folder has
	// another name now.
	moved := slices.ContainsFunc(others, func(other sight) bool { return other.mark == known })
	if mark == "" && !moved {
		mark = known
	}
	for _, other := range others {
		if err := s.apart(other, mark, found, known); err != nil {
			return "", err
		}
	}
	if found != "" {
		return mark, nil
	}

	if mark == "" {
		return rand.Text(), nil
	}
	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return "", err
	}
	if empty {
		return "", ErrLibrary
	}
	return mark, nil
}

// apart refuses a folder or a mark, "" for a new one, that is or may be that
// of another library.
func (s *Service) apart(other sight, mark, found, known string) error {
	switch {
	case other.same:
		return fmt.Errorf("this folder is that of %s too: correct kontor.yaml", called(other.name))
	case mark == "":
		return nil
	case other.err != nil && other.known == mark:
		return fmt.Errorf("this folder may be that of %s, which cannot be read: %w", called(other.name), other.err)
	case other.err != nil && found == "" && other.known == "" && s.changes.Library() != model.MusicLibrary:
		return fmt.Errorf("the folder known so far may be that of %s now, which cannot be read: %w", called(other.name), other.err)
	case other.mark == mark && found != known:
		return fmt.Errorf("%s has the same mark: if this folder is a copy, remove its file %s and adopt it again", called(other.name), scan.MarkName)
	}
	return nil
}

// ended makes sure no change is left open in the folder a name gets or loses:
// under the names the mark is known by, and under this one if it had another
// folder. The music alone has no names to mix up.
func (l Libraries) ended(name, mark, known string) error {
	s := l[name]
	names, err := s.marks.Holders(mark)
	if err != nil {
		return err
	}
	if len(l) > 1 && known != "" && known != mark {
		names = append(names, name)
	}
	for _, other := range names {
		id, err := s.changes.Of(other).Open()
		if err != nil {
			return err
		}
		if id != 0 {
			return fmt.Errorf("change %d of %s is not over: give its folder back that name in kontor.yaml, then start Kontor again or, if it is stuck, run \"kontor retry %d\"", id, called(other), id)
		}
	}
	return nil
}

// called is how a message speaks of a library.
func called(name string) string {
	if name == model.MusicLibrary {
		return "the music"
	}
	return fmt.Sprintf("the library %q", name)
}
