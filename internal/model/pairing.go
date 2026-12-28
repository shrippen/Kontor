package model

import "time"

// The choice for a file of a Pairing that is not a track.
const (
	NotPart  = -1 // it does not belong to the album and stays in the inbox
	Unchosen = -2 // nobody has said
)

// PairFault is why a folder or release could not be read for a Pairing; the
// page says it in the owner's language.
type PairFault string

const (
	FaultFolder  PairFault = "folder"  // the files
	FaultRelease PairFault = "release" // MusicBrainz has no such album to take
	FaultLater   PairFault = "later"   // MusicBrainz does not answer now
)

// Pairing is which file of an inbox folder is which track of a release, as
// the owner sets it by hand (E-08). It holds for exactly these files and
// this release.
type Pairing struct {
	Folder, Release string
	Title, Artist   string // of the release

	// What the folder held when it was read: written to since, the choice
	// holds no longer.
	Changed time.Time
	Files   int
	Bytes   int64

	Tracks []PairTrack
	Inbox  []PairFile
	Chosen []int     // per file of Inbox the track, or NotPart; nil: not chosen yet
	Bad    PairFault // why the folder or the release could not be read, or ""
	// Void: previews of the folder up to this change were made with another
	// choice and are not to be stored.
	Void int64
	// Saved is the assignment the owner saved, while the folder is read for
	// another one: it holds until a new one is saved. Its Saved is nil.
	Saved *Pairing
}

// Assigned is the assignment the owner saved, or nil.
func (p Pairing) Assigned() *Pairing {
	switch {
	case p.Chosen != nil:
		p.Saved = nil
		return &p
	case p.Saved == nil:
		return nil
	}
	out := *p.Saved
	out.Void = p.Void
	return &out
}

// Of says whether the folder still holds what was read.
func (p Pairing) Of(f Found) bool {
	return p.Changed.Equal(f.Changed) && p.Files == f.Files && p.Bytes == f.Bytes
}

// PairTrack is a track of the release.
type PairTrack struct {
	Disc, Number     int
	Title, Recording string
	Length           time.Duration
}

// PairFile is an audio file of the folder.
type PairFile struct {
	Name         string // below the folder
	Codec        string // as TagLib names it; "" if read before it was kept
	Sum          string
	Disc, Number int // as its tags say; 0: they do not
	Title        string
	Length       time.Duration
	Proposed     int   // the track Kontor is sure of, else Unchosen
	Heard        []int // the tracks it sounds like (E-16)
}
