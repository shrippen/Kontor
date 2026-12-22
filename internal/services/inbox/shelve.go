package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

var (
	// ErrNoLane means the target is none of auto, preview and bootleg.
	ErrNoLane = errors.New("no such lane: auto, preview or bootleg")
	// ErrNoShelve means the folder cannot be moved or thrown away now: a
	// preview of it waits or runs, or it lies in the lane already.
	ErrNoShelve = errors.New("this folder cannot be moved or deleted now")
)

// AskMoves queues the move of each folder to another lane (E-11), also
// one that is imported already. A folder that cannot be moved (unknown, a
// preview waits or runs, already in the lane) or finds the queue full is
// skipped and counted.
func (s *Service) AskMoves(folders []string, lane string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	if !slices.Contains(listed, lane) {
		return 0, 0, ErrNoLane
	}
	return s.askShelves(folders, ask{kind: askMove, lane: lane})
}

// AskTrash queues the folders to be put in the trash (E-11); never gone
// for good. Skipped and counted as AskMoves does.
func (s *Service) AskTrash(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	return s.askShelves(folders, ask{kind: askTrash})
}

func (s *Service) askShelves(folders []string, a ask) (taken, skipped int, err error) {
	for _, folder := range distinct(folders) {
		a.folder = folder
		err := s.askShelf(a)
		if skips(err) {
			skipped++
			continue
		}
		if err != nil {
			return taken, skipped, err
		}
		taken++
	}
	return taken, skipped, nil
}

func (s *Service) askShelf(a ask) error {
	if _, err := s.known(a.folder); err != nil {
		return err
	}
	if s.computing(a.folder) || (a.kind == askMove && strings.HasPrefix(a.folder, a.lane+"/")) {
		return ErrNoShelve
	}
	return s.enqueue(a)
}

// shelveLocked moves a folder to another lane or to the trash, unless an
// import of it is running or stuck. What fails on the folder is stored as
// its problem. The folder is searched anew where it lies now, and a
// preview of the owner for the old place can no longer be stored.
func (s *Service) shelveLocked(ctx context.Context, f model.Found, a ask) error {
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil {
		return err
	}
	if state == model.StateRunning || state == model.StateReverting || state == model.StateStuck {
		slog.Warn("ask dropped: the folder is being imported", "folder", f.Folder)
		return nil
	}
	if err := s.changes.Writable(); err != nil {
		return err
	}

	what, to := "move", plan.InLane(f.Folder, a.lane)
	if a.kind == askTrash {
		what, to = "delete", plan.InTrash(f.Folder, time.Now())
	}
	if err := s.shelve(f.Folder, to); err != nil {
		return s.outcome(ctx, f, what, err, retryNever)
	}
	slog.Info("album "+what+" done", "folder", f.Folder)
	return s.matches.Drop([]string{f.Folder})
}

// shelve plans and carries out the move of every file of an inbox folder.
func (s *Service) shelve(folder string, to model.Place) error {
	from := model.Place{Root: model.RootInbox, Rel: folder}
	names, err := scan.Names(s.folders, from)
	if err != nil {
		return err
	}

	held := make([]plan.Held, 0, len(names))
	for _, name := range names {
		sum, err := scan.SumAt(s.folders, model.Place{Root: model.RootInbox, Rel: folder + "/" + name})
		if err != nil {
			return err
		}
		held = append(held, plan.Held{Name: name, Sum: sum})
	}

	planned, err := plan.Shelve(folder, held, to)
	if err != nil {
		return err
	}
	if planned, err = s.changes.Preview(planned, model.OriginOwner); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	return s.changes.Apply(planned.ID)
}
