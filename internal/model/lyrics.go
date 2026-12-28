package model

import "time"

// LyricSource is a service that has lyrics, by its name in kontor.yaml.
type LyricSource string

const (
	SourceLRCLIB     LyricSource = "lrclib"
	SourceLRCRed     LyricSource = "lrcred"
	SourceLrcmux     LyricSource = "lrcmux"
	SourceUnison     LyricSource = "unison"
	SourceGenius     LyricSource = "genius"
	SourceMusixmatch LyricSource = "musixmatch"
)

// LyricSources are all, in the order they are asked unless kontor.yaml says
// another: those that name length and album first.
var LyricSources = []LyricSource{SourceLRCLIB, SourceLRCRed, SourceLrcmux, SourceUnison, SourceGenius, SourceMusixmatch}

// LyricQuery is the song whose lyrics are asked for.
type LyricQuery struct {
	Artist, Title, Album string
	Length               time.Duration
}

// Lyric is what a source has for a song. A source that does not name the
// album or the length of what it found leaves them empty.
type Lyric struct {
	Source LyricSource
	Text   string // "": the source has none
	Album  string
	Length time.Duration
}

// LyricExts are the files of lyrics Navidrome reads beside a track, the one it
// prefers first (A-15).
var LyricExts = []string{".ttml", ".yaml", ".yml", ".elrc", ".lrc", ".srt", ".txt"}

// SheetExts are the cue sheets and logs of a rip, which belong to an album as
// a whole (E-14).
var SheetExts = []string{".cue", ".log"}

// The files of lyrics Kontor writes.
const (
	ExtELRC = ".elrc" // with times of words
	ExtLRC  = ".lrc"
	ExtTXT  = ".txt" // plain text
	ExtSRT  = ".srt"
	ExtTTML = ".ttml"
)

// LyricFile is a file of lyrics beside a track, as the catalogue keeps it.
type LyricFile struct {
	Name string
	Text string // see scan.Shown; "" if it cannot be read
	// Clear means every letter of the file is known, so it can be written
	// anew.
	Clear bool
}

// Singing is whether a track is marked as instrumental (Y-04).
type Singing int

const (
	Sung Singing = iota
	Instrumental
)

// FoundAlbum is how many texts the searches found for one album (L-07).
type FoundAlbum struct {
	Folder, Artist, Title string
	Sure, Unsure          int
	Stamp                 string // of the sure texts, sent back with the yes
}
