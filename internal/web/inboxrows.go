package web

import (
	"cmp"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
)

// inboxArt is what of the inbox a page lists, the value of artKey.
type inboxArt string

const (
	artKey               = "art"
	artAll      inboxArt = ""
	artMusic    inboxArt = "musik"
	artBooks    inboxArt = "hoerbuecher"
	storeAtOnce          = 2 // so many ready albums get one button for all
	onlyField            = "nur"
	onlyClean            = "warnlos" // the value of the one button for all
)

// inboxBlock names a block of the page, as its section does.
type inboxBlock string

const (
	blockReady   inboxBlock = "bereit"
	blockYours   inboxBlock = "deins"
	blockWorking inboxBlock = "arbeit"
	blockStored  inboxBlock = "" // folded away, without an anchor
)

// heldKey names, as held.js sends it, a row that stays in its block though
// its turn passed on, so that it does not move while the owner is at it. The
// time is that of the row (Since, in nanoseconds), which orders its block; the
// number is that of the preview the row showed, 0 if it showed none:
//
//	halten=deins@1790000000000000000@12:preview/Fog
const heldKey = "halten"

// heldRow is where a held row was. left says what took one that is gone from
// the inbox, into where to if it was stored.
type heldRow struct {
	block  inboxBlock
	since  time.Time
	change int64
	left   model.Left
	into   string
	undo   int64      // the change that stored it, if it can be taken back, or 0
	face   model.Face // of the album it became
	anew   bool       // it is there, but another album than the row showed
}

// heldRows are the folders the query holds.
func heldRows(q url.Values) map[string]heldRow {
	held := map[string]heldRow{}
	for _, one := range q[heldKey] {
		place, folder, _ := strings.Cut(one, ":")
		block, numbers, _ := strings.Cut(place, "@")
		since, change, _ := strings.Cut(numbers, "@")
		nanos, errSince := strconv.ParseInt(since, 10, 64)
		id, errChange := strconv.ParseInt(change, 10, 64)
		if errSince != nil || errChange != nil {
			continue
		}
		switch b := inboxBlock(block); b {
		case blockReady, blockYours, blockWorking:
			held[folder] = heldRow{block: b, since: time.Unix(0, nanos), change: id}
		}
	}
	return held
}

// withLeft adds to the results the held folders that are gone from the inbox.
func withLeft(results []inbox.Result, held map[string]heldRow) []inbox.Result {
	out := slices.Clone(results)
	for folder, row := range held {
		if row.left != "" {
			out = append(out, inbox.Result{Found: model.Found{Folder: folder, Changed: row.since}})
		}
	}
	slices.SortFunc(out, func(a, b inbox.Result) int { return strings.Compare(a.Folder, b.Folder) })
	return out
}

// blockFor is where a row belongs by whose turn it is.
func blockFor(stage model.Stage) inboxBlock {
	switch stage {
	case model.StageReady:
		return blockReady
	case model.StageWorking:
		return blockWorking
	}
	return blockYours
}

// inboxRow is a folder of the music or a book, one of both.
type inboxRow struct {
	Music *inbox.Result
	Book  *books.Arrival
	Twin  bool // another row has its title: the folder tells them apart
	// Left is what took the folder of a held row that is gone, "" for one
	// that is there; Into is the library folder a stored one leads to.
	Left model.Left
	Into string
	Undo int64      // the change the row can take back, or 0
	Face model.Face // of the album there
	Anew bool       // another album than the held row showed
}

// Title names the row: the title of a book, else the name of the folder.
func (r inboxRow) Title() string {
	if r.Music != nil {
		return path.Base(r.Music.Folder)
	}
	if title := r.Book.Wanted().Title; title != "" {
		return title
	}
	return path.Base(r.Book.Folder)
}

// Path says whether a row names its folder: two would read the same, or a
// book is not called like its folder.
func (r inboxRow) Path() bool {
	return r.Twin || r.Book != nil && r.Title() != path.Base(r.Book.Folder)
}

// inboxList is the inbox in blocks by whose turn it is.
//
//	ready    a click stores it        ─┐ counted as menu and
//	yours    it waits for the owner    │ start page count them
//	working  Kontor is at it          ─┘
//	stored   stored, files lie there still
type inboxList struct {
	Art               inboxArt
	All, Music, Books int // how many wait, for the tabs
	// Turns are the listed ones by whose turn it is, wherever a row is held.
	Turns                 model.Count
	Ready, Yours, Working []inboxRow
	Stored                []inboxRow
	Picks                 []string // the ready albums nothing is wrong with, as their boxes name them
}

// List is what the page shows, in its blocks.
func (v inboxView) List() inboxList {
	return listOf(withLeft(v.Results, v.Held), v.Books, v.Art, v.Held)
}

// Theirs is how many of the listed ones wait for the owner.
func (l inboxList) Theirs() int { return l.Turns.All - l.Turns.Ready - l.Turns.Working }

// listOf sorts what waits into the blocks of the page; held folders go into
// the block named for them.
func listOf(results []inbox.Result, arrivals []books.Arrival, art inboxArt, held map[string]heldRow) inboxList {
	out := inboxList{Art: art}
	for _, r := range results {
		row := inboxRow{Music: &r, Left: held[r.Folder].left, Into: held[r.Folder].into, Undo: held[r.Folder].undo, Face: held[r.Folder].face, Anew: held[r.Folder].anew}
		if r.Import == model.StateApplied || row.Left != "" {
			if art != artBooks {
				out.put(cmp.Or(held[r.Folder].block, blockStored), row)
			}
			continue
		}
		out.Music++
		if art != artBooks {
			out.Turns.Waits(r.Stage())
			out.put(cmp.Or(held[r.Folder].block, blockFor(r.Stage())), row)
		}
	}
	for _, a := range arrivals {
		out.Books++
		if art != artMusic {
			out.Turns.Waits(a.Stage())
			out.put(blockFor(a.Stage()), inboxRow{Book: &a})
		}
	}
	out.All = out.Music + out.Books
	out.markTwins()
	for _, block := range [][]inboxRow{out.Ready, out.Yours, out.Working, out.Stored} {
		newestFirst(block)
	}
	return out
}

// markTwins marks the rows whose title another row has too.
func (l *inboxList) markTwins() {
	blocks := [][]inboxRow{l.Ready, l.Yours, l.Working, l.Stored}
	seen := map[string]int{}
	for _, block := range blocks {
		for _, row := range block {
			seen[row.Title()]++
		}
	}
	for _, block := range blocks {
		for i := range block {
			block[i].Twin = seen[block[i].Title()] > 1
		}
	}
}

func (l *inboxList) put(block inboxBlock, row inboxRow) {
	switch block {
	case blockReady:
		l.Ready = append(l.Ready, row)
		if row.Music != nil && atOnce(*row.Music) {
			l.Picks = append(l.Picks, strconv.FormatInt(row.Music.Seen(), 10)+":"+row.Music.Folder)
		}
	case blockWorking:
		l.Working = append(l.Working, row)
	case blockStored:
		l.Stored = append(l.Stored, row)
	default:
		l.Yours = append(l.Yours, row)
	}
}

// atOnce says whether the one button for all takes an album.
func atOnce(r inbox.Result) bool { return r.Stage() == model.StageReady && r.AtOnce() }

// AtOnce says whether the ready albums get one button for all of them.
func (l inboxList) AtOnce() bool { return len(l.Picks) >= storeAtOnce }

// rowLabel is the one label of a row and the state of its pill.
type rowLabel struct{ Key, State string }

// Label says what a folder of the music is about, the most pressing first.
func (r inboxRow) Label() rowLabel {
	m := r.Music
	if m.Stage() == model.StageWorking {
		return working(*m)
	}
	switch {
	case m.Import == model.StateRunning, m.Import == model.StateReverting:
		return rowLabel{"inbox.label.hung", "bad"} // nobody is at it
	case m.Import == model.StateApplied:
		return rowLabel{"inbox.import.applied", pill(m.Import)}
	case m.Import != "" && m.Import != model.StateUndone:
		return rowLabel{"inbox.import." + string(m.Import), "bad"}
	}
	if warnings := r.shown(); len(warnings) > 0 {
		return warned(leading(warnings))
	}
	return r.plain()
}

// leading is the warning a row is labelled with: the most serious one of the
// album itself, before a shut library, which the list tells above.
func leading(warnings []inbox.Warning) inbox.Warning {
	if warnings[0] == inbox.WarnShut && len(warnings) > 1 {
		return warnings[1]
	}
	return warnings[0]
}

// warned is how a warning reads; one taken back is no fault, so it is grey.
func warned(w inbox.Warning) rowLabel {
	switch w {
	case inbox.WarnUndone:
		return rowLabel{"inbox.import.undone", "off"}
	case inbox.WarnFailed:
		return rowLabel{"inbox.label.tried", "warn"} // "failed" is the search's
	}
	return rowLabel{"inbox.label." + string(w), "warn"}
}

// plain is the label of a folder with no warning to say.
func (r inboxRow) plain() rowLabel {
	m := r.Music
	switch {
	case m.Problem.Any():
		return rowLabel{"inbox.problem", "warn"}
	case m.Bootleg && m.Stage() == model.StageReady:
		return rowLabel{"inbox.label.bootleg", ""}
	case m.Stage() == model.StageReady:
		return rowLabel{"inbox.label.ready", "ok"}
	case m.Stale:
		return rowLabel{"inbox.label.stale", "warn"}
	case m.Failed:
		return rowLabel{"inbox.label.failed", "warn"}
	case m.Bootleg:
		return rowLabel{"inbox.label.bootleg", ""}
	case len(m.Candidates) == 0:
		return rowLabel{"inbox.nothing", "warn"}
	case m.Sure:
		return rowLabel{"inbox.sure", "ok"}
	}
	return r.doubted()
}

// doubted is the label of a release that is not sure: one is only to be
// checked, of several one is to be chosen.
func (r inboxRow) doubted() rowLabel {
	if len(r.Music.Candidates) == 1 {
		return rowLabel{"inbox.unsure", "warn"}
	}
	return rowLabel{"inbox.choose", "warn"}
}

// shown are the warnings a row says: a failed try only where one was made.
func (r inboxRow) shown() []inbox.Warning {
	return slices.DeleteFunc(r.Music.Warnings(), func(w inbox.Warning) bool {
		return w == inbox.WarnFailed && !r.Music.Problem.Attempted()
	})
}

// Also are what a row says beside its label: the further warnings, a problem
// they push off the label, and why the button for all passes a ready one by.
func (r inboxRow) Also() (keys []string) {
	label, warnings := r.Label(), r.shown()
	if r.hidesProblem(warnings) {
		keys = append(keys, "inbox.problem")
	}
	if r.Music.Unpaired {
		keys = append(keys, "inbox.label.unpaired")
	}
	for _, w := range warnings {
		// A shut library is told once above the list.
		if w == inbox.WarnShut {
			continue
		}
		if one := warned(w); one != label {
			keys = append(keys, one.Key)
		}
	}
	if r.Music.Prepared() && r.Music.Stage() == model.StageReady {
		keys = append(keys, "inbox.single")
	}
	return keys
}

// hidesProblem says whether a warning leads the label of a folder whose problem
// nothing was tried for, and none of them tells it: an album there already does.
func (r inboxRow) hidesProblem(warnings []inbox.Warning) bool {
	if !r.Music.Problem.Any() || r.Music.Problem.Attempted() || len(warnings) == 0 {
		return false
	}
	return !slices.Contains(warnings, inbox.WarnThere) && !slices.Contains(warnings, inbox.WarnTaken)
}

// Shut says whether the album may lie in a library folder nobody may read.
func (r inboxRow) Shut() bool { return slices.Contains(r.Music.Warnings(), inbox.WarnShut) }

// working is what Kontor is at with a folder.
func working(r inbox.Result) rowLabel {
	switch {
	case r.Computing:
		return rowLabel{"inbox.computing", "run"}
	case r.Searching:
		return rowLabel{"inbox.label.searching", "run"}
	case r.Queued, r.Importing:
		return rowLabel{"inbox.import.running", "run"}
	case r.Retry != nil:
		return rowLabel{"inbox.label.retry", "run"}
	}
	return rowLabel{"inbox.label.next", "run"}
}

// Matched says how sure the best release is, where the label of the row does
// not: the key of a text and the state of its pill.
func (r inboxRow) Matched() rowLabel {
	switch label := r.Label().Key; {
	case label == "inbox.sure", label == "inbox.choose", label == "inbox.unsure":
		return rowLabel{}
	case r.Music.Sure:
		return rowLabel{"inbox.sure", "ok"}
	}
	return r.doubted()
}

// Button names what opens a folder of the music: what there is to do with it.
func (r inboxRow) Button() string {
	m := r.Music
	switch {
	case m.There != nil:
		return "inbox.compare"
	case m.Stage() == model.StageYours && m.Askable && !m.Bootleg && !(m.Sure && len(m.Candidates) > 0):
		if len(m.Candidates) == 1 {
			return "inbox.check.one"
		}
		return "inbox.assign"
	}
	return "inbox.view"
}

// doing is what goes on with a row, or what became of it; inbox.js says what
// changed between two looks.
type doing string

const (
	doingPreview doing = "preview"
	doingStore   doing = "store"
	doingOther   doing = "busy"    // searched or moved
	doingPlanned doing = "planned" // it has a preview to store
	doingStored  doing = "stored"
	doingFailed  doing = "failed"
	doingLeft    doing = "gone" // trashed, moved or removed
	doingNothing doing = ""
)

// Doing says it of a row.
func (r inboxRow) Doing() doing {
	if r.Music == nil {
		return bookDoing(*r.Book)
	}
	if r.Left == model.LeftStored {
		return doingStored
	}
	if r.Left != "" {
		return doingLeft
	}
	m := r.Music
	switch {
	case m.Computing:
		return doingPreview
	case m.Storing:
		return doingStore
	case m.Searching || m.Queued || m.Importing:
		return doingOther
	case m.Import == model.StateApplied:
		return doingStored
	case m.Import != "" && m.Import != model.StateUndone:
		return doingFailed
	case m.Seen() != 0:
		return doingPlanned
	}
	return doingNothing
}

func bookDoing(a books.Arrival) doing {
	switch {
	case a.Storing:
		return doingStore
	case a.Building:
		return doingPreview
	case a.Moving || a.Asking:
		return doingOther
	case a.Failed != nil || a.Open != 0:
		return doingFailed
	case a.Change != nil:
		return doingPlanned
	}
	return doingNothing
}
