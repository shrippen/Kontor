package model

import "time"

// Compared is the entry of MusicBrainz an album is compared with (T-02).
type Compared struct {
	Release Release
	Asked   time.Time
	Change  int64 // the preview made of it, or 0
}

// FieldDiff is one tag of an album as the files have it and as MusicBrainz
// would write it.
type FieldDiff struct {
	Tag    string
	Album  bool // all tracks have it alike, before and after: one row
	Differ bool
	Kept   bool      // protected: never taken (T-03)
	Rows   []DiffRow // only those that differ, unless none does
}

// DiffRow is a field in one file, or in all of them.
type DiffRow struct {
	File    string // "": all tracks
	Is, Now []string
	Held    bool // differs, but is not picked beforehand
}

// Carried is a tag as the albums of the catalogue have it, told by their
// first track.
type Carried struct {
	Name    string
	Albums  int
	Example []string // the values of the first of them
	Folder  string   // of that one
}
