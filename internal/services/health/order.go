package health

import (
	"kontor/internal/model"
)

// Whether all is in order, what is wrong and what holds Kontor up. Unlike the
// rest of the package it asks the other services each time, for the start page
// and the maintenance. None of it waits for a disk.
//
//	Verdict ─► first library not known in full + Troubles
//	Holdups ─► per library what keeps it from going on by itself, the music first

// Block says what kind of thing keeps the music from being imported by itself.
type Block int

const (
	BlockNone    Block = iota
	BlockFolders       // folders nobody may look into: told as such already
	BlockOther
)

// Verdict is what says whether all is in order.
type Verdict struct {
	Unread  bool   // not all is known
	Library string // the first of which, model.MusicLibrary for the music
	Troubles
}

// Fine says whether all is in order, but for what is to be tidied up.
func (v Verdict) Fine() bool { return !v.Unread && !v.Any() }

// Troubles are what went wrong, in the music and the books alike.
type Troubles struct {
	Failing []Failing
	Unmoved int      // folders of the inbox whose import failed
	Unmade  []Unmade // the music first
	NotOver model.NotOver
}

// Any says whether anything went wrong.
func (t Troubles) Any() bool {
	return len(t.Failing) > 0 || t.Unmoved > 0 || len(t.Unmade) > 0 || t.NotOver.Count > 0
}

// Unmade are the albums or books of a library whose last change failed.
type Unmade struct {
	Library string
	model.NotOver
}

// Failing are the waiting books of one library whose tries failed.
type Failing struct {
	Library string
	model.Failing
}

// Holdup is a library in which Kontor does not go on by itself.
type Holdup struct {
	Library string
	Halts   []model.Halt // what its service says of it, if anything
}

// Verdict looks at all libraries. Gaps are those of the music: the caller asks
// them before all else, so that a scan that ends meanwhile vouches for nothing.
func (s *Service) Verdict(music model.Gaps) (out Verdict, err error) {
	if out.Unread, out.Library, err = s.unread(music); err != nil {
		return out, err
	}
	out.Troubles, err = s.Troubles()
	return out, err
}

// unread finds the first library that is not known in full, the music first.
func (s *Service) unread(music model.Gaps) (bool, string, error) {
	if !music.Known() {
		return true, model.MusicLibrary, nil
	}
	for _, name := range s.parts.Libraries {
		gaps, err := s.parts.From.BookGaps(name)
		if err != nil {
			return false, "", err
		}
		if !gaps.Known() {
			return true, name, nil
		}
	}
	return false, "", nil
}

// Troubles is what went wrong.
func (s *Service) Troubles() (out Troubles, err error) {
	if out.Failing, err = s.failing(); err != nil {
		return out, err
	}
	if out.Unmoved, err = s.parts.From.Unmoved(); err != nil {
		return out, err
	}
	failed, err := s.parts.From.Failed()
	if err != nil {
		return out, err
	}
	for _, name := range append([]string{model.MusicLibrary}, s.parts.Libraries...) {
		if found, ok := failed[name]; ok {
			out.Unmade = append(out.Unmade, Unmade{name, found})
		}
	}
	out.NotOver, err = s.parts.From.NotOver()
	return out, err
}

// failing are the libraries with waiting books that do not work now.
func (s *Service) failing() (out []Failing, err error) {
	for _, name := range s.parts.Libraries {
		found, err := s.parts.From.Failing(name)
		if err != nil {
			return nil, err
		}
		if found.Count > 0 {
			out = append(out, Failing{name, found})
		}
	}
	return out, nil
}

// Holdups are what keeps Kontor from going on by itself, the music first. What
// that is, the services say that do the work.
func (s *Service) Holdups() (out []Holdup, err error) {
	music, held, err := s.musicHoldup()
	if err != nil {
		return nil, err
	}
	if held {
		out = append(out, music)
	}

	for _, name := range s.parts.Libraries {
		halts, err := s.parts.From.BookHalts(name)
		if err != nil {
			return nil, err
		}
		if len(halts) > 0 {
			out = append(out, Holdup{name, halts})
		}
	}
	return out, nil
}

// musicHoldup is that of the music, and whether there is one.
func (s *Service) musicHoldup() (Holdup, bool, error) {
	out := Holdup{Library: model.MusicLibrary}
	shut, err := s.parts.From.Shut(model.MusicLibrary)
	if err != nil {
		return out, false, err
	}
	// Folders nobody may look into have their own words, so they are no halt.
	block, why, err := s.parts.From.Block()
	if err != nil {
		return out, false, err
	}
	if block == BlockOther {
		out.Halts = []model.Halt{{Flaw: why}}
	}

	// No import of music asks for the last scan, but after a failed one nothing
	// is calm: the folder may be away.
	running, failed := s.parts.From.Scan()
	held := len(shut.Told()) > 0 || len(s.parts.From.LanesShut()) > 0 || len(out.Halts) > 0 || !running && failed != ""
	return out, held, nil
}
