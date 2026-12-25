package web

import (
	"strconv"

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
)

// inboxRow is a folder of the music or a book, one of both.
type inboxRow struct {
	Music *inbox.Result
	Book  *books.Arrival
}

// inboxList is the inbox in blocks by whose turn it is.
//
//	ready    a click stores it        ─┐ counted as menu and
//	yours    it waits for the owner    │ start page count them
//	working  Kontor is at it          ─┘
//	stored   stored, files lie there still
type inboxList struct {
	Art                   inboxArt
	All, Music, Books     int // how many wait, for the tabs
	Ready, Yours, Working []inboxRow
	Stored                []inboxRow
	Picks                 []string // the ready albums, as their boxes name them
}

// List is what the page shows, in its blocks.
func (v inboxView) List() inboxList { return listOf(v.Results, v.Books, v.Art) }

// listOf sorts what waits into the blocks of the page.
func listOf(results []inbox.Result, arrivals []books.Arrival, art inboxArt) inboxList {
	out := inboxList{Art: art}
	for _, r := range results {
		row := inboxRow{Music: &r}
		if r.Import == model.StateApplied {
			if art != artBooks {
				out.Stored = append(out.Stored, row)
			}
			continue
		}
		out.Music++
		if art != artBooks {
			out.add(r.Stage(), row)
		}
	}
	for _, a := range arrivals {
		out.Books++
		if art != artMusic {
			out.add(a.Stage(), inboxRow{Book: &a})
		}
	}
	out.All = out.Music + out.Books
	return out
}

func (l *inboxList) add(stage model.Stage, row inboxRow) {
	switch stage {
	case model.StageReady:
		l.Ready = append(l.Ready, row)
		if row.Music != nil {
			l.Picks = append(l.Picks, strconv.FormatInt(row.Music.Seen(), 10)+":"+row.Music.Folder)
		}
	case model.StageWorking:
		l.Working = append(l.Working, row)
	default:
		l.Yours = append(l.Yours, row)
	}
}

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
	case m.Import != "":
		return rowLabel{"inbox.import." + string(m.Import), "bad"}
	case m.Problem != "":
		return rowLabel{"inbox.problem", "warn"}
	case len(m.Damaged) > 0:
		return rowLabel{"inbox.label.damaged", "warn"}
	case len(m.Albums) > 1:
		return rowLabel{"inbox.label.mixed", "warn"}
	case m.There != nil:
		return rowLabel{"inbox.label.there", "warn"}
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
	return rowLabel{"inbox.choose", "warn"}
}

// working is what Kontor is at with a folder.
func working(r inbox.Result) rowLabel {
	switch {
	case r.Computing:
		return rowLabel{"inbox.computing", "run"}
	case r.Searching:
		return rowLabel{"inbox.label.searching", "run"}
	case r.Queued, r.Importing:
		return rowLabel{"inbox.import.running", "run"}
	}
	return rowLabel{"inbox.label.next", "run"}
}

// Button names what opens a folder of the music: what there is to do with it.
func (r inboxRow) Button() string {
	m := r.Music
	switch {
	case m.There != nil:
		return "inbox.compare"
	case m.Stage() == model.StageYours && m.Askable && !m.Bootleg && !(m.Sure && len(m.Candidates) > 0):
		return "inbox.assign"
	}
	return "inbox.view"
}
