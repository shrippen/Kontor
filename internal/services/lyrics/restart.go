package lyrics

import (
	"context"

	"kontor/internal/services/jobs"
)

// What the owner asked for outlives a restart. A search asks again for the
// whole of it: the answers of the sources are kept, so none is fetched twice.
// A write looks at the files again, and a text that is written is left alone.

// wantedText is what is kept of a search of one album; Name "" is all tracks.
// File names are bytes: they need not be UTF-8.
type wantedText struct {
	Name []byte `json:"name,omitempty"`
}

// savedText is what is kept of writing the text of the editor.
type savedText struct {
	Name  []byte `json:"name"`
	Stamp string `json:"stamp"`
	Text  string `json:"text"`
}

// chosenText is a found text the owner ticked.
type chosenText struct {
	Name  []byte `json:"name"`
	Stamp string `json:"stamp"`
}

// written is what is kept of a write of one album: one of both.
type written struct {
	Saved  *savedText   `json:"saved,omitempty"`
	Chosen []chosenText `json:"chosen,omitempty"`
}

func (s *Service) searchWork(folder string, w wantedText) func(context.Context) error {
	return func(ctx context.Context) error {
		_, _, err := s.search(ctx, folder, string(w.Name))
		return err
	}
}

func (s *Service) writeWork(folder string, w written) func(context.Context) error {
	return func(context.Context) error {
		if w.Saved != nil {
			return s.save(folder, string(w.Saved.Name), w.Saved.Stamp, w.Saved.Text)
		}
		chosen := map[string]string{}
		for _, one := range w.Chosen {
			chosen[string(one.Name)] = one.Stamp
		}
		return s.writeFinds(folder, chosen, 0)
	}
}

func (s *Service) manyWork(_ string, folders [][]byte) func(context.Context) error {
	picked := make([]string, len(folders))
	for i, folder := range folders {
		picked[i] = string(folder)
	}
	return func(ctx context.Context) error { return s.searchMany(ctx, picked) }
}

// resumes tells the queues how the requests come back after a restart. Read-only,
// a write waits for a start that may write.
func (s *Service) resumes() {
	jobs.ResumeData(s.parts.Queue, runSearch, s.searchWork)
	jobs.ResumeData(s.parts.Sweeps, runSearchMany, s.manyWork)
	if s.parts.Mode == Writable {
		jobs.ResumeData(s.parts.Queue, runWrite, s.writeWork)
		return
	}
	s.parts.Queue.Resume(runWrite, jobs.Later)
}
