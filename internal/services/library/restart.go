package library

import (
	"context"
	"encoding/json"

	"kontor/internal/services/jobs"
)

// Only the writing of a preview outlives a restart: a preview is just shown
// and asked for again.

// writing is what is kept of a write beside its folder.
type writing struct {
	Change int64  `json:"change"`
	Owner  []byte `json:"owner,omitempty"` // of pictures; bytes: it need not be UTF-8
}

// addWrite queues a write that a restart keeps.
func (s *Service) addWrite(kind jobs.Kind, folder string, w writing, run func(context.Context) error) error {
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return s.edits.queue.Add(jobs.Job{Kind: kind, Key: folder, Data: data, Run: run})
}

// resumes tells the queue how the writes come back after a restart.
func (s *Service) resumes() {
	resume := func(kind jobs.Kind, run func(folder string, w writing) func(context.Context) error) {
		s.edits.queue.Resume(kind, func(folder string, data []byte) (func(context.Context) error, error) {
			var w writing
			if err := json.Unmarshal(data, &w); err != nil {
				return nil, err
			}
			return run(folder, w), nil
		})
	}
	resume(runEdit, func(folder string, w writing) func(context.Context) error { return s.editRun(folder, w.Change) })
	resume(runPictures, func(_ string, w writing) func(context.Context) error { return s.pictureRun(string(w.Owner), w.Change) })
}
