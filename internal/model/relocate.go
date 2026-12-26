package model

// Moving an album by the path rules (S-03).

// MoveState is how far one album of a move plan is.
type MoveState string

const (
	MoveWaiting MoveState = "waiting"
	MoveDone    MoveState = "done"
	MoveSkipped MoveState = "skipped" // see Why
)

// Relocating is one album of a move the owner started, as stored: it survives
// a restart.
type Relocating struct {
	Run           int64 // the number its change has
	Seq           int   // its place in the run
	Folder, Title string
	Stamp         string // of what the preview showed
	State         MoveState
	Why           string // why it was skipped, else ""
}
