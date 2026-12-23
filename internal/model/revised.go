package model

import "time"

// Revision is one thing MusicBrainz says otherwise than the files (Z-03).
type Revision struct {
	Tracks []string `json:"tracks,omitempty"` // "1-3" is the third of the first disc; none: the album
	Tag    string   `json:"tag"`
	Is     string   `json:"is"`            // in the files
	Now    string   `json:"now,omitempty"` // "": the release, or its track, is there no more
}

// Revised is an album that MusicBrainz differs from.
type Revised struct {
	Folder, Artist, Title string
	ReleaseID             string
	Asked                 time.Time
	Changes               []Revision
}
