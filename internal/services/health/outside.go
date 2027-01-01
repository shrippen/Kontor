package health

import (
	"time"

	"kontor/internal/model"
)

// again is how long a like answer of a service is not written anew: a run asks
// each second.
const again = time.Minute

type heard struct {
	at      time.Time
	problem model.OutsideProblem
}

// Heard keeps how a request to a service ended. OutsideAnswered: well. No
// address and no error text is kept.
func (s *Service) Heard(name model.OutsideService, problem model.OutsideProblem, status int) {
	now := s.now()
	s.mu.Lock()
	last, known := s.heard[name]
	skip := known && (last.problem == model.OutsideAnswered) == (problem == model.OutsideAnswered) && now.Sub(last.at) < again
	// What a driver reads in the answer says more than its status, heard before.
	read := problem == model.OutsidePro || problem == model.OutsideKey
	skip = skip && (!read || last.problem == problem)
	if !skip {
		s.heard[name] = heard{now, problem}
	}
	s.mu.Unlock()
	if skip {
		return
	}

	if problem == model.OutsideAnswered {
		warn("keep an answer of a service", s.parts.Store.Answered(name, now))
		return
	}
	warn("keep a failure of a service", s.parts.Store.Unanswered(name, now, problem, status))
}
