package library

import (
	"context"

	"kontor/internal/services/jobs"
)

// Only the writing of a preview outlives a restart: a preview is just shown
// and asked for again.

// writing is what is kept of a write beside its folder.
type writing struct {
	Change int64  `json:"change"`
	Owner  []byte `json:"owner,omitempty"` // of pictures; bytes: it need not be UTF-8
}

// editWork writes a preview of an edit, pictureWork one of pictures.
func (s *Service) editWork(folder string, w writing) func(context.Context) error {
	return s.editRun(folder, w.Change)
}

func (s *Service) pictureWork(_ string, w writing) func(context.Context) error {
	return s.pictureRun(string(w.Owner), w.Change)
}

// resumes tells the queue how the writes come back after a restart.
func (s *Service) resumes() {
	jobs.ResumeData(s.edits.queue, runEdit, s.editWork)
	jobs.ResumeData(s.edits.queue, runPictures, s.pictureWork)
	jobs.ResumeData(s.edits.queue, runRename, s.renameWork)
}
