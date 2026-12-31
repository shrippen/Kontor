package model

// Batch names what one line of the history stands for: the changes of a run, or
// those that took changes of it back. Run is 0 for a change on its own.
type Batch struct {
	Library string
	Run     int64
	Back    bool // the undos, not the run itself
}

// NotOver counts changes that are not over, or failed, and names the first of them.
type NotOver struct {
	Count  int
	Oldest int64 // its number, 0 for none
}

// BatchSum is a Batch and how its changes stand.
type BatchSum struct {
	Batch
	Newest int64      // its latest change, see Change.When
	Kind   ChangeKind // of the changes of the run, also for Back
	Total  int
	Done   int // applied
	Undone int
	Failed int
	Stuck  int
	Cut    int // interrupted
	Busy   int // run now
	Hits   int // that fit the filter asked with, else Total
}
