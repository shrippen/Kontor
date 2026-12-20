package model

import "time"

// ChangeKind says what asked for a change.
type ChangeKind string

const (
	ChangeImport ChangeKind = "import"
	ChangeUndo   ChangeKind = "undo"
)

// ChangeState is where a change stands:
//
//	planned ─► running ─► applied ─► undone
//	              ├─► failed   taken back, nothing changed
//	              └─► stuck    neither finished nor taken back
type ChangeState string

const (
	StatePlanned ChangeState = "planned"
	StateRunning ChangeState = "running"
	StateApplied ChangeState = "applied"
	StateUndone  ChangeState = "undone"
	StateFailed  ChangeState = "failed"
	StateStuck   ChangeState = "stuck"
)

// Change is a plan for one album and, once applied, its log entry.
type Change struct {
	ID      int64
	Kind    ChangeKind
	Title   string
	Folder  string // the library folder it touches
	State   ChangeState
	Note    string // why it failed
	Undoes  int64  // the change this one takes back, or 0
	Created time.Time
	Steps   []Step
}

// StepKind is one of the ways a file may be altered.
type StepKind string

const (
	StepCopy StepKind = "copy" // From to To, with the tags changed on the way
	StepMove StepKind = "move" // From to To
	StepTags StepKind = "tags" // From and To are the same file
)

// Step alters one file. Before and After hold only the tags that change.
type Step struct {
	Kind   StepKind
	From   Place
	To     Place
	Size   int64 // of From when planned; 0: not known
	Before Tags
	After  Tags
	Done   bool
}
