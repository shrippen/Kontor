package model

// Halt is a reason for which nothing of an inbox is taken in by itself.
type Halt struct {
	Why  BookHeld // "" for the music
	Flaw string   // more of that, or ""
}

// Failing are the waiting books of a library Kontor tried to take in, in vain,
// and those that wait with them.
type Failing struct {
	Count int
	Flaw  string // why, of the first that has a reason; "" if none could be kept
}
