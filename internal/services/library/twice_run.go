package library

import (
	"context"
	"slices"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// ErrNoPick means the picks do not go with the preview.
var ErrNoPick = model.BadInput("this pick is not of the preview")

const (
	skipStays SkipWhy = "stays" // the album that was to stay is not as shown
	skipKept  SkipWhy = "kept"  // another pick keeps it, or it goes already
)

// Pick is a pair of the preview the owner wants done.
type Pick struct {
	Pair int
	Swap bool // Stays goes, Gone stays
}

// Removal is a pick as it is done.
type Removal struct {
	Gone, Stays Side
}

// Chosen is what the picks do to the preview id, and what of them is left out
// because an album would both stay and go.
//
//	A goes for B, B goes for C ─► A goes, B stays
func (s *Service) Chosen(id int64, picks []Pick) (out []Removal, left []Skip, err error) {
	if s.many == nil {
		return nil, nil, ErrReadOnly
	}
	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	return s.many.chosen(id, picks)
}

// chosen is Chosen; the caller holds m.mu.
func (m *many) chosen(id int64, picks []Pick) (out []Removal, left []Skip, err error) {
	if m.now.Stage != StagePlanned || m.now.Purpose != ForTwice || m.now.ID != id {
		return nil, nil, ErrNoEdit
	}
	goes, stays := map[string]bool{}, map[string]bool{}
	for _, pick := range picks {
		if pick.Pair < 0 || pick.Pair >= len(m.now.Pairs) || pick.Swap && !m.now.Pairs[pick.Pair].Either {
			return nil, nil, ErrNoPick
		}
		pair := m.now.Pairs[pick.Pair]
		one := Removal{Gone: pair.Gone, Stays: pair.Stays}
		if pick.Swap {
			one = Removal{Gone: pair.Stays, Stays: pair.Gone}
		}

		gone, kept := one.Gone.Folders[0], one.Stays.Folders[0]
		if goes[gone] || stays[gone] || goes[kept] {
			left = append(left, Skip{Folder: gone, Why: skipKept})
			continue
		}
		goes[gone], stays[kept] = true, true
		out = append(out, one)
	}
	return out, left, nil
}

// AskRemove queues putting the picked albums in the trash.
func (s *Service) AskRemove(id int64, picks []Pick) error {
	if !s.canRun() {
		return ErrReadOnly
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	removals, _, err := m.chosen(id, picks)
	if err != nil {
		return err
	}
	if len(removals) == 0 {
		return ErrNonePicked
	}
	run, err := m.log.NextRun()
	if err != nil {
		return err
	}

	kept := keptRun{Purpose: ForTwice, Run: run, Apart: true}
	for _, one := range removals {
		kept.Twice = append(kept.Twice, keptTwice{Title: one.Gone.Title, Gone: bytesOf(one.Gone.Folders), GoneStamp: one.Gone.stamp,
			Stays: bytesOf(one.Stays.Folders), StaysStamp: one.Stays.stamp})
	}
	return s.startKept(kept)
}

func bytesOf(folders []string) (out [][]byte) {
	for _, folder := range folders {
		out = append(out, []byte(folder))
	}
	return out
}

func stringsOf(folders [][]byte) (out []string) {
	for _, folder := range folders {
		out = append(out, string(folder))
	}
	return out
}

// removeTasks remove the albums of a run of picks.
func (s *Service) removeTasks(kept keptRun, before made) (out []task) {
	for _, one := range kept.Twice {
		folder := string(one.Gone[0])
		out = append(out, task{folder: folder, do: unless(before, folder, func() error { return s.removeOne(one, kept.Run) })})
	}
	return out
}

// removeOne puts one album in the trash, if it and the one that stays are still
// as shown.
func (s *Service) removeOne(one keptTwice, run int64) error {
	ctx := context.Background()
	gone, stays := stringsOf(one.Gone), stringsOf(one.Stays)
	if err := s.asShown(ctx, gone, one.GoneStamp); err != nil {
		return err
	}

	var folders []plan.Folder
	for _, folder := range gone {
		place := model.Place{Root: model.RootLibrary, Rel: folder}
		held, err := s.held(ctx, place)
		if err != nil {
			return err
		}
		folders = append(folders, plan.Folder{Path: folder, Held: held})
	}
	planned, err := plan.Remove(one.Title, folders, time.Now())
	if err != nil {
		return err
	}
	planned.Run = run
	planned, err = s.edits.changes.Preview(planned, model.OriginOwner)
	if err != nil {
		return err
	}

	// Asked under the lock: no other change may take it away in between.
	still := func() error {
		if s.asShown(ctx, stays, one.StaysStamp) != nil {
			return &leftOut{why: skipStays, other: stays[0]}
		}
		busy := slices.ContainsFunc(stays, func(folder string) bool {
			id, _, err := s.many.log.FolderBusy(folder)
			return err != nil || id != 0
		})
		if busy {
			return &leftOut{why: skipStays, other: stays[0]}
		}
		return nil
	}
	return s.written(planned.ID, s.edits.changes.ApplyIf(planned.ID, still))
}

// asShown is ErrStale unless the files of the folders are those of the preview.
func (s *Service) asShown(ctx context.Context, folders []string, stamp string) error {
	now, _, err := s.filesOf(ctx, folders, nil)
	if err != nil {
		return err
	}
	if now.stamp != stamp {
		return ErrStale
	}
	return nil
}

func (s *Service) held(ctx context.Context, folder model.Place) ([]plan.Held, error) {
	names, err := scan.Names(s.folders, folder)
	if err != nil {
		return nil, err
	}
	return change.Sums(ctx, s.folders, folder, names)
}
