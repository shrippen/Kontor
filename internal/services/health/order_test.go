package health

import (
	"reflect"
	"testing"

	"kontor/internal/model"
)

const plays = "Plays"

// orderly is a service whose other services have nothing to tell.
func orderly() *Service {
	return New(Parts{Libraries: []string{"Novels", plays}, From: Sources{
		Shut:      func(string) (model.Shut, error) { return nil, nil },
		Block:     func() (Block, string, error) { return BlockNone, "", nil },
		LanesShut: func() model.Shut { return nil },
		Scan:      func() (bool, string) { return false, "" },
		Unmoved:   func() (int, error) { return 0, nil },
		BookGaps:  func(string) (model.Gaps, error) { return model.Gaps{}, nil },
		BookHalts: func(string) ([]model.Halt, error) { return nil, nil },
		Failing:   func(string) (model.Failing, error) { return model.Failing{}, nil },
		Failed:    func() (map[string]model.NotOver, error) { return nil, nil },
		NotOver:   func() (model.NotOver, error) { return model.NotOver{}, nil },
	}})
}

// All is in order while every library is known and nothing went wrong; else the
// first unknown one is named, the music first, and what went wrong in order.
func TestVerdict(t *testing.T) {
	s := orderly()
	if got, err := s.Verdict(model.Gaps{}); err != nil || !got.Fine() {
		t.Fatalf("%+v %v", got, err)
	}

	s.parts.From.BookGaps = func(name string) (model.Gaps, error) { return model.Gaps{Partial: name == plays}, nil }
	if got, err := s.Verdict(model.Gaps{}); err != nil || got.Fine() || !got.Unread || got.Library != plays {
		t.Errorf("books: %+v %v", got, err)
	}
	s.parts.From.Failing = func(name string) (model.Failing, error) { return model.Failing{Count: len(name) - 5}, nil }
	s.parts.From.Failed = func() (map[string]model.NotOver, error) {
		return map[string]model.NotOver{plays: {Count: 2}, model.MusicLibrary: {Count: 1}}, nil
	}
	got, err := s.Verdict(model.Gaps{Partial: true})
	want := Verdict{Unread: true, Library: model.MusicLibrary, Troubles: Troubles{
		Failing: []Failing{{"Novels", model.Failing{Count: 1}}},
		Unmade:  []Unmade{{model.MusicLibrary, model.NotOver{Count: 1}}, {plays, model.NotOver{Count: 2}}},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

// What holds Kontor up: the music first, its shut folders without a halt of
// their own, then the libraries with halts.
func TestHoldups(t *testing.T) {
	s := orderly()
	check := func(name string, want ...Holdup) {
		t.Helper()
		if got, err := s.Holdups(); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	music := Holdup{Library: model.MusicLibrary}
	check("calm")

	s.parts.From.Scan = func() (bool, string) { return true, "away" }
	check("reading")
	s.parts.From.Scan = func() (bool, string) { return false, "away" }
	check("scan failed", music)
	s.parts.From.Scan = func() (bool, string) { return false, "" }

	s.parts.From.Block = func() (Block, string, error) { return BlockFolders, "auto", nil }
	check("folders without any shut")
	s.parts.From.LanesShut = func() model.Shut { return model.Shut{"auto"} }
	check("lanes", music)

	s.parts.From.Block = func() (Block, string, error) { return BlockOther, "read-only", nil }
	s.parts.From.BookHalts = func(name string) ([]model.Halt, error) {
		if name != plays {
			return nil, nil
		}
		return []model.Halt{{Why: model.HeldScan, Flaw: "gone"}}, nil
	}
	music.Halts = []model.Halt{{Flaw: "read-only"}}
	check("both", music, Holdup{plays, []model.Halt{{Why: model.HeldScan, Flaw: "gone"}}})
}
