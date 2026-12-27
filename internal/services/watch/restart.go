package watch

import (
	"context"
	"encoding/json"

	"kontor/internal/model"
)

// noData marks a job as kept over a restart, with nothing beside its key.
const noData = "{}"

// wanted is what is kept of a search.
type wanted struct {
	Kind model.WatchKind `json:"kind"`
	Name string          `json:"name"`
}

// resumes tells the queue how the owner's requests come back after a restart.
func (s *Service) resumes() {
	s.queue.Resume(runReleases, func(id string, _ []byte) (func(context.Context) error, error) {
		return s.releasesRun(id), nil
	})
	s.queue.Resume(runSearch, func(_ string, data []byte) (func(context.Context) error, error) {
		var w wanted
		if err := json.Unmarshal(data, &w); err != nil {
			return nil, err
		}
		return s.searchRun(searchKey{kind: w.Kind, name: w.Name}), nil
	})
}
