package model

import "time"

// Original is an entry of backup: a folder or a loose file directly in it, the
// sources of an audiobook that was made into an m4b elsewhere.
type Original struct {
	Name    string
	Loose   bool // a file, which is then the only one of Files and has its Name
	Problem OriginalProblem
	Files   []OriginalFile // all below it; the audio files first, in the order they are heard
}

// OriginalFile is a file of an Original, by its name below it, "CD1/01.mp3".
type OriginalFile struct {
	File
	Length time.Duration // of an audio file, as its head says
	// Estimated says that Length may be a guess from size and bit rate, as for
	// an MP3 of variable bit rate without a head that counts its frames.
	Estimated bool
	Said      BookSaid // what its tags name
	Problem   string   // why it cannot be read, or ""
}

// OriginalProblem is why not all of an Original can be seen or moved.
type OriginalProblem string

const (
	OriginalShut OriginalProblem = "shut" // no right to all of it
	OriginalOdd  OriginalProblem = "odd"  // it holds a link, a pipe or the like
	OriginalOwn  OriginalProblem = "own"  // it holds a file Kontor left half written
	// OriginalUnread means that a file in it went while Kontor looked.
	OriginalUnread OriginalProblem = "unread"
)
