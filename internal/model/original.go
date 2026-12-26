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

// Measured is a file as it was when an original was checked, with how long its
// sound lasts by the samples; 0 if it was not decoded.
type Measured struct {
	File
	Length time.Duration
}

// CheckVerdict is what came of decoding an original and its m4b.
type CheckVerdict string

const (
	// CheckOpen means that the original was measured, but no one book is meant.
	CheckOpen       CheckVerdict = ""
	CheckPassed     CheckVerdict = "good"
	CheckLength     CheckVerdict = "length"     // the m4b is not as long as the original
	CheckUnreadable CheckVerdict = "unreadable" // a file of one of them
)

// OriginalCheck is what was found when an original was decoded to its end.
type OriginalCheck struct {
	Name            string // of the original
	Library, Folder string // of the book it was compared with; "": none
	Verdict         CheckVerdict
	File            string // the unreadable one, "backup/Fog/1.mp3"
	At              time.Time
	Sources         []Measured // all files of the original then
	M4B             []Measured // the audio files of the book then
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
