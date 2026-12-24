package model

import (
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Shut are the folders of a root that Kontor has no right to look into, by their
// paths below it. What the catalogue has of them is kept, and nothing new is
// concluded: nobody knows what lies there.
//
// Names are compared in any case and Unicode form, as a disk may take "ann" for
// "Ann": rather one folder too many counts as unknown.
type Shut []string

// Holds says whether a folder is one of them or lies in one.
func (s Shut) Holds(folder string) bool {
	return slices.ContainsFunc(s, func(shut string) bool { return within(shut, folder) })
}

// Touches says whether not all of a folder is known: it Holds it, or one of them
// lies in it.
func (s Shut) Touches(folder string) bool {
	return s.Holds(folder) || slices.ContainsFunc(s, func(shut string) bool { return within(folder, shut) })
}

// lostFound is where a check of the disk puts what it finds. It lies at the top, and
// by design only root may look into it.
const lostFound = "lost+found"

// Told are those the owner can do something about.
func (s Shut) Told() Shut {
	return slices.DeleteFunc(slices.Clone(s), func(folder string) bool { return folder == lostFound })
}

// By are those for which Touches holds.
func (s Shut) By(folder string) (out Shut) {
	for _, shut := range s {
		if (Shut{shut}).Touches(folder) {
			out = append(out, shut)
		}
	}
	return out
}

// within says whether a folder is another or lies in it; all lies in ".".
func within(outer, folder string) bool {
	outer, folder = strings.ToLower(norm.NFC.String(outer)), strings.ToLower(norm.NFC.String(folder))
	return outer == "." || outer == folder || strings.HasPrefix(folder, outer+"/")
}
