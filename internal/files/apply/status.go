package apply

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"kontor/internal/files"
	"kontor/internal/files/audio"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Where a step stands is read from the files alone, so that a change can be
// finished after a crash.

// Status compares the files of a step with what it expects.
func (w *Writer) Status(step model.Step) (Status, error) {
	if step.Kind == model.StepWrite {
		return w.written(step)
	}
	from, to, err := w.ends(step)
	if err != nil {
		return "", err
	}
	fromThere, err := files.Exists(from)
	if err != nil {
		return "", err
	}
	toThere, err := files.Exists(to)
	if err != nil {
		return "", err
	}

	if toThere {
		if step.Kind == model.StepMove && fromThere {
			return besideMoved(step, to)
		}
		return choose(After, Foreign)(w.arrived(step, from, to))
	}
	if !fromThere {
		return Lost, nil
	}
	if step.Kind == model.StepMove {
		if err := movable(from, step.To.Root); err != nil {
			return "", err
		}
	}
	return choose(Before, Lost)(hasSum(from, step.FromSum))
}

// besideMoved is Status of a move with both files there. A move leaves no
// From behind, unless the log knows it is done and To is what it wrote:
// then another file took the place of From, as a new file takes the place
// of a replaced one, even if it is byte for byte the same.
func besideMoved(step model.Step, to string) (Status, error) {
	done, err := hasSum(to, step.ToSum)
	if step.ToSum == "" || !done || err != nil {
		return Foreign, err
	}
	return After, nil
}

// movable refuses a link that is to go to the trash: there it may lead
// nowhere, or out of the folders, and could not come back.
func movable(path string, to model.Root) error {
	if to != model.RootTrash {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrLink, path)
	}
	return nil
}

// written is Status of a write step: it has no source, FromSum is the hash
// of the content.
func (w *Writer) written(step model.Step) (Status, error) {
	if err := errors.Join(keepsBackup(step), w.keepsArtists(step)); err != nil {
		return "", err
	}
	to, err := w.folders.Abs(step.To)
	if err != nil {
		return "", err
	}
	there, err := files.Exists(to)
	if err != nil {
		return "", err
	}
	if !there {
		return Before, nil
	}
	return choose(After, Foreign)(hasSum(to, step.FromSum))
}

func choose(yes, no Status) func(bool, error) (Status, error) {
	return func(fits bool, err error) (Status, error) {
		if err != nil {
			return "", err
		}
		if fits {
			return yes, nil
		}
		return no, nil
	}
}

// arrived tells whether To is what the step wrote. After a crash its hash
// may be missing: then tags and sound must do.
func (w *Writer) arrived(step model.Step, from, to string) (bool, error) {
	switch {
	case step.ToSum != "":
		return hasSum(to, step.ToSum)
	case step.Kind == model.StepMove || (len(step.After) == 0 && step.Images != model.ImagesDrop):
		return hasSum(to, step.FromSum)
	}

	// What cannot be read is not ours; TagLib would wait for a pipe.
	if files.Ordinary(to) != nil {
		return false, nil
	}
	if step.Images == model.ImagesDrop {
		count, err := imageCount(to)
		if count != 0 || err != nil {
			return false, nil
		}
	}
	if differs, err := differing(to, step.After); differs != "" || err != nil {
		return false, nil
	}
	fits, err := sameSound(from, to)
	return fits && err == nil, nil
}

// Sum returns the hash of a whole file.
func (w *Writer) Sum(place model.Place) (string, error) {
	return scan.SumAt(w.folders, place)
}

// hasSum says whether the file at path has this hash. A pipe or the like that
// took its place is another file, not a failure to read: the change ends.
func hasSum(path, want string) (bool, error) {
	got, err := scan.Sum(path)
	if errors.Is(err, files.ErrOdd) {
		return false, nil
	}
	return err == nil && got == want, err
}

func sameSound(a, b string) (bool, error) {
	soundA, err := audio.Sum(a)
	if err != nil {
		return false, err
	}
	soundB, err := audio.Sum(b)
	return err == nil && soundA == soundB, err
}

// differing names a tag that has other values in the file, or "".
func differing(path string, tags model.Tags) (string, error) {
	if len(tags) == 0 {
		return "", nil
	}
	now, err := scan.Tags(path)
	if err != nil {
		return "", err
	}
	for name, values := range tags {
		if !audio.SameValues(name, now[name], values) {
			return name, nil
		}
	}
	return "", nil
}
