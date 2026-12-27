package model

// Trashed is a change that put, or is putting, files in the trash of its
// library.
type Trashed struct {
	ID       int64
	Library  string
	Kind     ChangeKind
	State    ChangeState
	Replaced bool     // it took the place of a library folder
	Retired  bool     // it took originals out of backup
	Undoes   int64    // the change it takes back, or 0
	Files    []string // where it put them, below the trash
}
