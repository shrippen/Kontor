package jobs

import (
	"context"
	"encoding/json"
)

// Work makes the Run of a job from its key and what is kept beside it: one
// function for a job asked now and one that comes back after a restart.
type Work[D any] func(key string, data D) func(context.Context) error

// AddData queues a job of work that a restart keeps, data as JSON.
func AddData[D any](q *Queue, kind Kind, key string, data D, work Work[D]) error {
	kept, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.Add(Job{Kind: kind, Key: key, Data: kept, Run: work(key, data)})
}

// ResumeData tells how a job queued by AddData comes back, see Resume.
func ResumeData[D any](q *Queue, kind Kind, work Work[D]) {
	q.Resume(kind, func(key string, kept []byte) (func(context.Context) error, error) {
		var data D
		if err := json.Unmarshal(kept, &data); err != nil {
			return nil, err
		}
		return work(key, data), nil
	})
}
