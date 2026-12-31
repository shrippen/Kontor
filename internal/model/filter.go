package model

// ChangeFilter narrows the history; the zero value narrows nothing.
type ChangeFilter struct {
	Text  string // part of a title or folder, in any case
	Sort  ChangeSort
	Stand ChangeStand
}

// ChangeSort is what a change did, coarser than change.Deed; "" is any.
type ChangeSort string

const (
	SortStore    ChangeSort = "store"
	SortTags     ChangeSort = "tags" // and the text of a book
	SortPictures ChangeSort = "pictures"
	SortLyrics   ChangeSort = "lyrics"
	SortMove     ChangeSort = "move"
	SortRemoved  ChangeSort = "removed" // to the trash
	SortInbox    ChangeSort = "inbox"   // moved or split in the inbox
)

// ChangeSorts are all, as offered.
var ChangeSorts = []ChangeSort{SortStore, SortTags, SortPictures, SortLyrics, SortMove, SortRemoved, SortInbox}

// ChangeStand is where a listed change stands; "" is any.
type ChangeStand string

const (
	StandFailed ChangeStand = "failed" // or stuck
	StandUndone ChangeStand = "undone"
)

// ChangeStands are all, as offered.
var ChangeStands = []ChangeStand{StandFailed, StandUndone}

// Narrows says whether the filter leaves anything out.
func (f ChangeFilter) Narrows() bool { return f != ChangeFilter{} }
