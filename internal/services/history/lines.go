package history

import (
	"kontor/internal/model"
	"kontor/internal/services/change"
)

// samples is how many changes of a run its line names.
const samples = 20

// Line is a row of the history: a change, or a whole run with the Entry of its
// newest change.
type Line struct {
	Entry
	Run   *Run   // nil for a change on its own
	Cause *Entry // the change that holds up its undo, or nil
}

// Run is the changes one order of the owner made, or those that took them back.
type Run struct {
	model.BatchSum
	Deed change.Deed
	Some []model.Change // first those that need the owner, see repos.Samples
}

// Rest is how many changes Some leaves out.
func (r Run) Rest() int { return r.Total - len(r.Some) }

// Page lists a page of the history, latest end first, from page 1 on, and says
// whether older ones follow. A run is one line, at its newest change.
func (s *Service) Page(filter model.ChangeFilter, page int) (lines []Line, more bool, err error) {
	// One more than shown tells whether a next page is there.
	batches, err := s.log.Batches(filter, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return nil, false, err
	}
	if more = len(batches) > pageSize; more {
		batches = batches[:pageSize]
	}

	var runs []model.Batch
	var ids []int64
	for _, b := range batches {
		ids = append(ids, b.Newest)
		if b.Total > 1 {
			runs = append(runs, b.Batch)
		}
	}
	some, err := s.log.Samples(filter, runs, samples)
	if err != nil {
		return nil, false, err
	}
	if lines, err = s.alone(ids); err != nil {
		return nil, false, err
	}
	for i, b := range batches {
		if b.Total > 1 {
			lines[i].Run = &Run{BatchSum: b, Deed: lines[i].Deed, Some: some[b.Batch]}
		}
	}
	return lines, more, s.causes(lines)
}

// PageOf is Page for the changes of one run, each a line.
func (s *Service) PageOf(of model.Batch, page int) (lines []Line, more bool, err error) {
	ids, err := s.log.OfBatch(of, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return nil, false, err
	}
	if more = len(ids) > pageSize; more {
		ids = ids[:pageSize]
	}
	if lines, err = s.alone(ids); err != nil {
		return nil, false, err
	}
	return lines, more, s.causes(lines)
}

// causes gives each line that another change holds up that change. Those not on
// the page are read together, not line by line.
func (s *Service) causes(lines []Line) error {
	// A run has no button of its own, and one that waits needs no reason.
	held := func(l Line) bool { return l.Run == nil && !l.Waiting && l.Other != 0 }
	shown := map[int64]Entry{}
	for _, l := range lines {
		shown[l.ID] = l.Entry
	}
	var missing []int64
	for _, l := range lines {
		if _, ok := shown[l.Other]; held(l) && !ok {
			missing = append(missing, l.Other)
		}
	}
	read, err := s.log.Several(missing)
	if err != nil {
		return err
	}

	for i := range lines {
		if !held(lines[i]) {
			continue
		}
		cause, ok := shown[lines[i].Other]
		if !ok {
			cause = Entry{Change: read[lines[i].Other]}
			if err := s.told(&cause); err != nil {
				return err
			}
		}
		lines[i].Cause = &cause
	}
	return nil
}

// alone makes a line of each change.
func (s *Service) alone(ids []int64) ([]Line, error) {
	writers, err := s.log.Writers(ids)
	if err != nil {
		return nil, err
	}
	out := make([]Line, 0, len(ids))
	for _, id := range ids {
		e, err := s.entry(id, writers)
		if err != nil {
			return nil, err
		}
		out = append(out, Line{Entry: e})
	}
	return out, nil
}

// told fills in what the change did, and to what. An undo is told by the change
// it takes back.
func (s *Service) told(e *Entry) error {
	c := e.Change
	if c.Kind == model.ChangeUndo && c.Undoes != 0 {
		undone, err := s.log.Get(c.Undoes)
		if err != nil {
			return err
		}
		c = undone
	}
	e.Deed, e.Lane = change.DeedOf(c), change.Lane(c)
	e.Name, e.By = change.NameOf(c)
	return nil
}
