package model

import (
	"path"
	"slices"
)

// Shut are the folders of a root that Kontor has no right to look into, by their
// paths below it. What the catalogue has of them is kept, and nothing new is
// concluded: nobody knows what lies there.
type Shut []string

// lostFound is where a check of the disk puts what it finds. It lies at the top, and
// by design only root may look into it.
const lostFound = "lost+found"

// Told are those the owner can do something about.
func (s Shut) Told() Shut {
	return slices.DeleteFunc(slices.Clone(s), func(folder string) bool { return folder == lostFound })
}

// ShutSet is a Shut to ask about many folders.
//
// Names are compared in any case and Unicode form, as a disk may take "ann" for
// "Ann": rather one folder too many counts as unknown.
type ShutSet struct {
	at    map[string]string // by the form to compare
	below map[string]Shut   // those that lie in a folder, at any depth; not for the root
}

// Set makes one of them.
func (s Shut) Set() ShutSet {
	out := ShutSet{at: map[string]string{}, below: map[string]Shut{}}
	for _, folder := range s {
		form := alike(folder)
		out.at[form] = folder
		for up := path.Dir(form); up != "."; up = path.Dir(up) {
			out.below[up] = append(out.below[up], folder)
		}
	}
	return out
}

// alike is not AnyCaseForm: odd bytes are all the same here, as rather one folder
// too many counts as unknown than one too few.
func alike(folder string) string { return lowered(folder) }

// Holds says whether a folder is one of them or lies in one.
func (s ShutSet) Holds(folder string) bool { return s.above(folder) != "" }

// Touches says whether not all of a folder is known: it Holds it, or one of them
// lies in it. The root is no such folder: its own files are known.
func (s ShutSet) Touches(folder string) bool { return len(s.By(folder)) > 0 }

// By are those for which Touches holds.
func (s ShutSet) By(folder string) Shut {
	if len(s.at) == 0 {
		return nil
	}
	if at := s.above(folder); at != "" {
		return Shut{at}
	}
	return slices.Clone(s.below[alike(folder)])
}

// above is the one a folder is or lies in, or "".
func (s ShutSet) above(folder string) string {
	if len(s.at) == 0 {
		return ""
	}
	for at := alike(folder); at != "."; at = path.Dir(at) {
		if shut := s.at[at]; shut != "" {
			return shut
		}
	}
	return ""
}
