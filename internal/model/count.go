package model

import (
	"cmp"
	"slices"
)

// Count is how many things of one kind wait for the owner, with what the
// start page says of them.
type Count struct {
	All     int
	Ready   int    // in the inbox: a click stores them
	Working int    // in the inbox: Kontor is at them
	Latest  string // of the new releases: the title of the newest
	Maybe   int    // of the announced releases: may be out by now

	// Of the entries to tidy up, each once in either:
	Misplaced int // the rules want another folder
	Coverless int
	Bare      int // folders without music, so no albums
}

// Stage says whose turn something that waits in the inbox is.
type Stage string

const (
	StageReady   Stage = "ready"   // a click stores it
	StageWorking Stage = "working" // Kontor is at it
	StageYours   Stage = "yours"   // it waits for the owner
)

// Waits counts one more that waits in the inbox.
func (c *Count) Waits(stage Stage) {
	c.All++
	switch stage {
	case StageReady:
		c.Ready++
	case StageWorking:
		c.Working++
	}
}

// Plus adds the count of another part, such as the audiobooks to the music.
func (c Count) Plus(other Count) Count {
	return Count{All: c.All + other.All, Ready: c.Ready + other.Ready, Working: c.Working + other.Working, Latest: cmp.Or(c.Latest, other.Latest), Maybe: c.Maybe + other.Maybe,
		Misplaced: c.Misplaced + other.Misplaced, Coverless: c.Coverless + other.Coverless,
		Bare: c.Bare + other.Bare}
}

// misplaced and coverless are the kinds of hints Count tells apart.
var (
	misplaced = map[HintKind]bool{HintCase: true, HintFolder: true, HintRule: true, BookHintFolder: true}
	coverless = map[HintKind]bool{HintCover: true, BookHintCover: true}
)

// CountHints counts what has a hint, by the kinds of the hints of each folder.
func CountHints(kinds map[string][]HintKind) Count {
	out := Count{All: len(kinds)}
	for _, of := range kinds {
		var moves, uncovered bool
		for _, kind := range of {
			moves, uncovered = moves || misplaced[kind], uncovered || coverless[kind]
		}
		if moves {
			out.Misplaced++
		}
		if uncovered {
			out.Coverless++
		}
		if slices.Contains(of, HintBare) {
			out.Bare++
		}
	}
	return out
}
