package health

import (
	"slices"

	"kontor/internal/model"
)

type diagCounts struct {
	Albums         int            `yaml:"albums"`
	Tracks         int            `yaml:"tracks"`
	BookLibraries  int            `yaml:"audiobook_libraries"`
	Books          map[string]int `yaml:"books"`
	InboxByLane    map[string]int `yaml:"inbox"`
	Changes        []diagCount    `yaml:"changes"`
	Jobs           []diagCount    `yaml:"jobs"`
	FailedJobsDays int64          `yaml:"failed_jobs_30_days"`
}

// diagCount is how many changes or jobs are of a kind and state.
type diagCount struct {
	Kind  string `yaml:"kind"`
	State string `yaml:"state"`
	Error string `yaml:"error,omitempty"`
	Last  string `yaml:"last,omitempty"`
	Count int    `yaml:"count"`
}

type diagTrouble struct {
	Changes []diagCount `yaml:"changes"`
	Jobs    []diagCount `yaml:"jobs"`
}

var (
	changeKinds = []model.ChangeKind{model.ChangeImport, model.ChangeShelve, model.ChangeEdit, model.ChangeText,
		model.ChangeMove, model.ChangePicture, model.ChangeRemove, model.ChangeUndo}
	changeStates = []model.ChangeState{model.StatePlanned, model.StateRunning, model.StateReverting,
		model.StateApplied, model.StateUndone, model.StateFailed, model.StateStuck, model.StateCut}
	jobStates = []JobState{JobWaiting, JobRunning, JobFailed}
	// jobKinds are the kinds of all queues; a test reads them from the code.
	jobKinds = []string{
		"audible", "concerts.search", "discover.search", "edit", "edit.write", "example", "fix", "history.retry", "history.trash", "history.undo",
		"inbox.move", "inbox.pair", "inbox.preview", "inbox.recheck", "inbox.search", "inbox.split", "inbox.store",
		"inbox.storeall", "inbox.trash", "inbox.void", "lane", "length",
		"library.compare", "library.edit", "library.ending", "library.look", "library.loudness", "library.many.form",
		"library.many.plan", "library.many.run", "library.pictures", "library.spellings", "library.wanted",
		"look", "lyrics.search", "lyrics.search.many", "lyrics.write", "musicbrainz",
		"originals", "originals.read", "originals.retire", "originals.retire-all",
		"preview", "recheck", "sample", "store", "tidy",
		"volumes.all", "volumes.one",
		"waiting.check", "waiting.discogs", "waiting.read", "watch.releases", "watch.search",
	}
)

// add counts one more like it, or the first; Last is the newest.
func add(to []diagCount, one diagCount) []diagCount {
	i := slices.IndexFunc(to, func(c diagCount) bool { return c.Kind == one.Kind && c.State == one.State && c.Error == one.Error })
	if i < 0 {
		return append(to, one)
	}
	to[i].Count += one.Count
	to[i].Last = max(to[i].Last, one.Last)
	return to
}

func (s *Service) diagCounts(out *diagnosis) (err error) {
	c := &out.Counts
	c.BookLibraries, c.Books, c.InboxByLane = len(s.parts.Libraries), map[string]int{}, map[string]int{}
	if c.Albums, c.Tracks, err = s.parts.Store.Albums(); err != nil {
		return err
	}

	books, err := s.parts.Store.Books()
	if err != nil {
		return err
	}
	for library, n := range books {
		c.Books[s.libraryName(library)] += n
	}
	folders, err := s.parts.Store.Waiting()
	if err != nil {
		return err
	}
	for _, folder := range folders {
		c.InboxByLane[laneOf(folder)]++
	}

	changes, err := s.parts.Store.ChangeCounts()
	for _, one := range changes {
		c.Changes = add(c.Changes, diagCount{Kind: oneOf(one.Kind, changeKinds), State: oneOf(one.State, changeStates), Count: one.Count})
	}
	return err
}

// diagTrouble adds what did not go through, and counts the jobs on the way.
func (s *Service) diagTrouble(out *diagnosis) error {
	broken, err := s.parts.Store.BrokenChanges(s.now().Add(-recent))
	if err != nil {
		return err
	}
	for _, one := range broken {
		found := diagCount{Kind: oneOf(one.Kind, changeKinds), State: oneOf(one.State, changeStates), Last: hour(one.When), Count: 1}
		if one.State != model.StateCut { // its note says no more than that
			found.Error = namedIn(one.Note, s.diag.Known)
		}
		out.Trouble.Changes = add(out.Trouble.Changes, found)
	}

	if s.diag.Jobs != nil {
		for _, job := range s.diag.Jobs() {
			found := diagCount{Kind: oneOf(job.Kind, jobKinds), State: oneOf(job.State, jobStates), Count: 1}
			if job.State != JobFailed {
				out.Counts.Jobs = add(out.Counts.Jobs, found)
				continue
			}
			found.Error = kindOf(job.Err, s.diag.Known)
			out.Trouble.Jobs = add(out.Trouble.Jobs, found)
		}
	}

	days, err := s.parts.Store.Days(failedJobs)
	since := s.now().Add(-recent).Format(model.DateFormat)
	for _, day := range days {
		if day.Day >= since {
			out.Counts.FailedJobsDays += day.Value
		}
	}
	return err
}
