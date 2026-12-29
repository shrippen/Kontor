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
	empty bool   // its folder may be an empty mount point
	err   error  // its folder cannot be read: mark, same and empty are not known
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
// began in can end. And while a library is not mounted, nobody gets its mark:
// a folder that has it may be a copy.
//
// With the music the inbox of all libraries is adopted too; told gets what was
// done with it and, if it has another mark now, which changes wait for it.
func (l Libraries) Adopt(name string, told ...func(InboxAdoption, []int64)) error {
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
	if err := l.ended(name, mark, found, known); err != nil {
		return err
	}
	if found == "" {
		err = s.mark(mark)
	} else {
		err = s.marks.Set(mark)
	}
	// The inbox of all libraries goes with the music.
	if err != nil || name != model.MusicLibrary {
		return err
	}
	did, err := s.adoptInbox()
	if err != nil {
		return fmt.Errorf("%s is adopted; only the mark of the inbox is missing: %w", called(name), err)
	}
	var waiting []int64
	if did == InboxMarked || did == InboxTaken {
		if waiting, err = l.waitingForInbox(); err != nil {
			return err
		}
	}
	for _, tell := range told {
		tell(did, waiting)
	}
	return nil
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
			empty, err := scan.Empty(service.folders, model.RootLibrary)
			if err != nil {
				seen <- sight{err: err}
				return
			}
			mark, err := service.writer.Mark()
			seen <- sight{mark: mark, same: same, empty: empty, err: err}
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

	// Empty, and its known mark is not there: not mounted. With no other
	// library, a mark in the folder is trusted.
	if known != "" && found != known && (found == "" || len(others) > 0) {
		empty, err := scan.Empty(s.folders, model.RootLibrary)
		if err != nil {
			return "", err
		}
		if empty {
			return "", s.named(s.unmounted())
		}
	}
	if mark == "" {
		return rand.Text(), nil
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
	case other.known == mark && (other.err != nil || other.empty):
		return other.away()
	case other.err != nil && found == "" && other.known == "" && s.changes.Library() != model.MusicLibrary:
		return fmt.Errorf("the folder known so far may be that of %s now, which cannot be read: mount that one, or give this folder a name in kontor.yaml that was not used yet: %w", called(other.name), other.err)
	case other.mark == mark && found != known:
		return fmt.Errorf("%s has the same mark: if this folder is a copy, remove its file %s and adopt it again", called(other.name), scan.MarkName)
	}
	return nil
}

// away is why the mark of a library that is not there stays with it.
func (other sight) away() error {
	state := "is empty"
	if other.err != nil {
		state = fmt.Sprintf("cannot be read (%v)", other.err)
	}
	text := fmt.Sprintf("this folder has the mark of %s, whose own folder %s: mount that one; if this folder is a copy, remove its file %s and adopt it again",
		called(other.name), state, scan.MarkName)
	if other.name != model.MusicLibrary {
		text += "; if it is the library itself under a new name, give the other folder another name in kontor.yaml, not used yet"
	}
	return errors.New(text)
}

// ended makes sure no change is left open in the folder a name gets or loses:
// under the names the mark is known by, and under this one if it had another
// folder, or may have had. The music alone has no names to mix up.
func (l Libraries) ended(name, mark, found, known string) error {
	s := l[name]
	names, err := s.marks.Holders(mark)
	if err != nil {
		return err
	}
	if len(l) > 1 && known != "" && known != found {
		names = append(names, name)
	}
	for _, other := range names {
		open, err := s.changes.Of(other).Open()
		if err != nil {
			return err
		}
		if len(open) == 0 {
			continue
		}
		began := false
		if other == name {
			if began, err = s.beganHere(open); err != nil {
				return err
			}
		}
		if began && known == mark {
			continue // only the mark got lost
		}

		err = stillOpen(open[0], other, name)
		if began && found != "" {
			// A copy looks the same: only the owner can tell.
			return fmt.Errorf("%w; if this is the folder it began in and not a copy, remove its file %s and adopt it again", err, scan.MarkName)
		}
		return err
	}
	return nil
}

// beganHere tells whether a file of one of these changes lies in this folder.
func (s *Service) beganHere(ids []int64) (bool, error) {
	for _, id := range ids {
		change, err := s.changes.Get(id)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(change.Steps, s.traced) {
			return true, nil
		}
	}
	return false, nil
}

// traced tells whether the file a step has put into the library lies there,
// or the one it has yet to take out.
func (s *Service) traced(step model.Step) bool {
	place, want := step.To, step.ToSum
	if step.From.Root == model.RootLibrary && step.To.Root != model.RootLibrary {
		place, want = step.From, step.FromSum
	}
	if want == "" || place.Root != model.RootLibrary {
		return false
	}
	// A file that cannot be read proves nothing.
	sum, err := scan.SumAt(s.folders, place)
	return err == nil && sum == want
}

// stillOpen says how to end the change of the library owner that keeps name
// from being adopted, and what is left if its folder is lost.
func stillOpen(id int64, owner, name string) error {
	back := "give its folder back that name in kontor.yaml"
	lost := "give this folder a name that was not used yet"
	if owner == model.MusicLibrary {
		back = "name its folder under \"library:\" in kontor.yaml again"
		lost = "adopt this one without \"libraries:\" in kontor.yaml"
	}
	text := fmt.Sprintf("change %d of %s is not over: %s, then start Kontor again or, if it is stuck, run \"kontor retry %d\"", id, called(owner), back, id)
	if owner == name {
		text += "; if that folder is lost, " + lost
	}
	return errors.New(text)
}

// called is how a message speaks of a library.
func called(name string) string {
	if name == model.MusicLibrary {
		return "the music"
	}
	return fmt.Sprintf("the library %q", name)
}
