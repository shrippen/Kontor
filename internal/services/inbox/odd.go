package inbox

import (
	"errors"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// problemOf is what a failed search keeps as the problem of its folder.
func problemOf(err error) model.FolderProblem {
	if odd, ok := errors.AsType[*scan.OddError](err); ok {
		return model.FolderProblem{Kind: model.ProblemOdd, File: odd.File}
	}
	if errors.Is(err, prepare.ErrNoNames) {
		return model.FolderProblem{Kind: model.ProblemNameless}
	}
	return model.FolderProblem{Kind: model.ProblemOther, Text: err.Error()}
}

// Odd is the file in the folder that is a pipe, socket or device, or "".
func (r Result) Odd() string {
	return r.Problem.Names(model.ProblemOdd)
}

// oddIn names the pipe or the like in an inbox folder, or "".
func (s *Service) oddIn(folder string) (string, error) {
	return scan.Odd(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
}

// lookAgain lets a folder go whose pipe or the like is gone, or is another now:
// what was said of it is forgotten, and without the time of its last write it
// is searched anew. Its list of files does not show all that is odd (a hidden
// folder, where a link leads), so it is walked; no other folder is.
func (s *Service) lookAgain(f model.Found) (model.Found, error) {
	had := Result{Found: f}.Odd()
	if had == "" {
		return f, nil
	}
	if has, err := s.oddIn(f.Folder); err != nil || has == had {
		return f, nil // still there, or nobody can tell
	}

	s.bootlegs.mu.Lock()
	delete(s.bootlegs.by, f.Folder)
	s.bootlegs.mu.Unlock()
	s.misread.mu.Lock()
	delete(s.misread.by, f.Folder) // nor does its cover wait
	s.misread.mu.Unlock()

	f.Problem, f.Changed, f.Damaged, f.Misnamed, f.Albums = model.FolderProblem{}, time.Unix(0, 0), nil, nil, nil
	return f, s.matches.Set(f)
}

// lookAgainAt is lookAgain for every folder that is still in the inbox.
func (s *Service) lookAgainAt(stored, current map[string]model.Found) error {
	for folder, f := range stored {
		if _, ok := current[folder]; !ok {
			continue
		}
		f, err := s.lookAgain(f)
		if err != nil {
			return err
		}
		stored[folder] = f
	}
	return nil
}
