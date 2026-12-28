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
	// Groups has the secondary types of each release group it is on, e.g.
	// {{"Live"}, {}}; none: AcoustID names no release group.
	Groups [][]string
}

// SoundOff is how a track sounds unlike its tags.
type SoundOff string

const (
	SoundOther  SoundOff = ""       // another recording altogether
	SoundLive   SoundOff = "live"   // a live recording of what is tagged
	SoundStudio SoundOff = "studio" // the studio recording of what is tagged as live
)

// TaggedSound is what the tags of an audio file say it is.
type TaggedSound struct {
	AlbumFile
	Artist      string
	Title       string
	RecordingID string // "" if the tags name none
	Length      time.Duration
	Album       string
	ReleaseType []string // of the album, e.g. {"album", "live"}
}

// Misheard is a track whose tags name another recording than its sound is.
type Misheard struct {
	Folder       string
	Disc, Number int
	Artist       string // as tagged, like Title
	Title        string
	Heard        SoundRecording
	Off          SoundOff
}
