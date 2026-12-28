package model

import "time"

// SoundHit is one result of AcoustID for a file: how alike the sounds are, 1 at
// most, and the recordings it knows for it.
type SoundHit struct {
	Score      float64
	Recordings []SoundRecording
}

// SoundRecording is a MusicBrainz recording as AcoustID names it; it may know
// the ID alone.
type SoundRecording struct {
	ID      string
	Title   string
	Artists []string
	Length  time.Duration // 0: not told
}

// TaggedSound is what the tags of an audio file say it is.
type TaggedSound struct {
	AlbumFile
	Artist      string
	Title       string
	RecordingID string // "" if the tags name none
	Length      time.Duration
}

// Misheard is a track whose tags name another recording than its sound is.
type Misheard struct {
	Folder       string
	Disc, Number int
	Artist       string // as tagged, like Title
	Title        string
	Heard        SoundRecording
}
