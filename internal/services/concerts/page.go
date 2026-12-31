package concerts

import (
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Concert is one on the page.
type Concert struct {
	checks.Near
	Name    string // of the artist
	Watched bool
	Heard   bool
}

// Trouble is a source that could not be asked last time.
type Trouble struct {
	Source model.OutsideService
	Why    model.SourceTrouble
}

// Overview is what the page shows.
type Overview struct {
	On        bool
	Searching bool
	Ran       bool      // a run has been
	Asked     time.Time // when the last run ended for a source, zero if never
	Tickets   bool      // Ticketmaster is asked too: there is a key
	Artists   int       // whose concerts are wanted
	Radius    float64   // km
	Concerts  []Concert
	Unplaced  int // concerts whose place is not known
	Troubles  []Trouble
}

// Overview reads the concerts from the database.
func (s *Service) Overview() (Overview, error) { return s.overviewAt(time.Now()) }

func (s *Service) overviewAt(now time.Time) (Overview, error) {
	// The queue first: a run that ends meanwhile must not leave the page
	// without its result.
	out := Overview{On: s.On(), Searching: s.parts.Queue.Busy(runSearch, "")}
	if !out.On {
		return out, nil
	}
	out.Radius, out.Tickets = s.parts.Where.RadiusKm(), s.parts.Tickets != nil
	if err := s.sources(&out); err != nil {
		return out, err
	}
	artists, err := s.artists()
	if err != nil {
		return out, err
	}
	out.Artists = len(artists)
	stored, err := s.parts.Store.All(now.Add(-keepFor))
	if err != nil {
		return out, err
	}

	// Only of those wanted now: who is no longer watched is gone at once.
	wanted := map[string]artist{}
	for _, a := range artists {
		wanted[a.ID] = a
	}
	found := stored[:0]
	for _, c := range stored {
		if _, ok := wanted[c.Artist]; ok {
			found = append(found, c)
		}
	}
	circle := checks.Circle{Home: s.parts.Where.Home(), RadiusKm: out.Radius}
	near, unplaced := checks.Concerts(found, circle, now.Format(model.DateFormat))
	out.Unplaced = unplaced
	for _, n := range near {
		a := wanted[n.Artist]
		out.Concerts = append(out.Concerts, Concert{Near: n, Name: a.Name, Watched: a.Watched, Heard: a.Heard})
	}
	return out, nil
}

// sources fills in when they were asked and what failed, in the order asked.
func (s *Service) sources(out *Overview) error {
	states, err := s.parts.Store.Sources()
	if err != nil {
		return err
	}
	asked := []model.OutsideService{model.ServiceMusicBrainz}
	if out.Tickets {
		asked = []model.OutsideService{model.ServiceTicketmaster, model.ServiceMusicBrainz}
	}
	for _, source := range asked {
		state, ran := states[source]
		if !ran {
			continue
		}
		out.Ran = true
		if state.Ran.After(out.Asked) {
			out.Asked = state.Ran
		}
		if state.Trouble != model.TroubleNone {
			out.Troubles = append(out.Troubles, Trouble{Source: source, Why: state.Trouble})
		}
	}
	return nil
}
