package library

import (
	"context"
	"path"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Correcting endings (#288): a file gets the extension its content asks for,
// and nothing else of it changes. Files beside it keep their names, as only
// the extension of the track differs.
//
//	01.mp3 (FLAC), 01.lrc ─► 01.flac, 01.lrc
//
//	page ─► AskRename ─► jobs: look, plan, preview ─► AskRenameWrite ─► jobs: apply

const (
	runRename jobs.Kind = "library.ending"
	// cueExt is a sheet that names the files of an album; it is not changed.
	cueExt = ".cue"
)

// NameTaken is why an album is not corrected: the new name is there already.
type NameTaken struct{ Name string }

func (e *NameTaken) Error() string { return "a file of this name is there already: " + e.Name }

// NameLong is why an album is not corrected: the new name would be longer than
// the system takes.
type NameLong struct{ Name string }

func (e *NameLong) Error() string { return "the new name of this file would be too long: " + e.Name }

// Ending is where correcting the endings of an album stands.
type Ending struct {
	Title   string
	Files   []model.Misnamed // as the last scan found them
	Can     bool             // false while read-only
	Waiting bool             // a preview or the renaming waits or runs
	Failed  error
	Planned int64 // the change the preview shows, or 0
	Steps   []change.StepView
	Cue     bool // a .cue sheet is in the folder
}

// Ending says where correcting the endings of an album stands.
func (s *Service) Ending(folder string) (Ending, error) {
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return Ending{}, err
	}
	misnamed, err := s.albums.Misnamed()
	if err != nil {
		return Ending{}, err
	}
	out := Ending{Title: entry.Album.HistoryName(), Files: misnamed[folder]}
	out.Cue = slices.ContainsFunc(entry.Others, func(f model.File) bool { return strings.EqualFold(path.Ext(f.Name), cueExt) })
	queue := s.edits.queue
	if queue == nil {
		return out, nil
	}
	out.Can, out.Waiting = queue.Serving(), queue.Busy(runRename, folder)
	if out.Waiting {
		return out, nil
	}
	out.Failed = queue.Err(runRename, folder)

	planned, err := s.edits.changes.PlannedRename(folder)
	if err != nil {
		return out, err
	}
	out.Planned, out.Steps = planned.ID, change.View(planned)
	return out, nil
}

// AskRename queues the preview of the corrected names.
func (s *Service) AskRename(folder string) error {
	entry, err := s.editable(folder)
	if err != nil {
		return err
	}
	title := entry.Album.HistoryName()
	return s.edits.queue.Add(jobs.Job{Kind: runRename, Key: folder, Run: func(ctx context.Context) error {
		return s.previewRename(ctx, folder, title)
	}})
}

// AskRenameWrite queues carrying out the preview the page showed.
func (s *Service) AskRenameWrite(folder string, id int64) error {
	if _, err := s.editable(folder); err != nil {
		return err
	}
	planned, err := s.edits.changes.PlannedRename(folder)
	if err != nil {
		return err
	}
	if id == 0 || planned.ID != id {
		return ErrNoEdit
	}
	return jobs.AddData(s.edits.queue, runRename, folder, writing{Change: id}, s.renameWork)
}

func (s *Service) renameWork(_ string, w writing) func(context.Context) error {
	return func(context.Context) error {
		// Done already: a second click, or a job repeated after a restart.
		done, err := s.edits.changes.Get(w.Change)
		if err != nil || done.State == model.StateApplied {
			return err
		}
		return s.written(w.Change, s.edits.changes.Apply(w.Change))
	}
}

// previewRename plans on the files as they are now.
func (s *Service) previewRename(ctx context.Context, folder, title string) error {
	place := model.Place{Root: model.RootLibrary, Rel: folder}
	names, err := scan.Every(s.folders, place)
	if err != nil {
		return err
	}
	// Without case and Unicode form, as a disk may take both for one.
	held := map[string]bool{}
	for _, name := range names {
		held[model.AnyCaseForm(name)] = true
	}
	found, err := scan.MisnamedIn(s.folders, place)
	if err != nil {
		return err
	}

	var shifts []plan.Shift
	for _, file := range found {
		// A disc folder below is an album of its own.
		if strings.Contains(file.File, "/") || !file.Format.Renamable() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		to := file.Format.Rename(file.File)
		if len(to) > paths.LongestName {
			return &NameLong{Name: file.File}
		}
		if held[model.AnyCaseForm(to)] {
			return &NameTaken{Name: to}
		}
		held[model.AnyCaseForm(to)] = true

		from := path.Join(folder, file.File)
		sum, err := scan.SumAt(s.folders, model.Place{Root: model.RootLibrary, Rel: from})
		if err != nil {
			return err
		}
		shifts = append(shifts, plan.Shift{From: from, To: path.Join(folder, to), Sum: sum})
	}
	if len(shifts) == 0 {
		return ErrSame
	}

	planned, err := plan.Relocate(title, folder, folder, shifts)
	if err != nil {
		return err
	}
	_, err = s.edits.changes.Preview(planned, model.OriginOwner)
	return err
}
