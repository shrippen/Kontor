package watch

import (
	"context"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// wanted is what is kept of a search.
type wanted struct {
	Kind model.WatchKind `json:"kind"`
	Name string          `json:"name"`
}

// resumes tells the queue how the owner's requests come back after a restart.
func (s *Service) resumes() {
	jobs.ResumeData(s.queue, runReleases, s.releasesWork)
	jobs.ResumeData(s.queue, runSearch, s.searchWork)
}

func (s *Service) releasesWork(id string, _ struct{}) func(context.Context) error {
	return s.releasesRun(id)
}

func (s *Service) searchWork(_ string, w wanted) func(context.Context) error {
	return s.searchRun(searchKey{kind: w.Kind, name: w.Name})
}
