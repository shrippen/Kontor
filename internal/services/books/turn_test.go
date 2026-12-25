package books

import (
	"errors"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// Whose turn a book is for each label that says why it is not taken in.
func TestHeldTurn(t *testing.T) {
	const working, yours = model.StageWorking, model.StageYours
	turns := map[model.BookHeld]model.Stage{
		model.HeldNext: working, model.HeldMoving: working, model.HeldScan: working, model.HeldUnread: working,
		model.HeldAsk: working, model.HeldAway: working, model.HeldBusy: working, model.HeldAnswer: working,

		model.HeldOwner: yours, model.HeldTried: yours, model.HeldFolders: yours, model.HeldASIN: yours, model.HeldASINs: yours,
		model.HeldTags: yours, model.HeldTwin: yours, model.HeldLibrary: yours, model.HeldCare: yours, model.HeldName: yours,
		model.HeldAuthor: yours, model.HeldUnknown: yours, model.HeldLength: yours, model.HeldPlace: yours, model.HeldRetry: yours, model.HeldFailed: yours,
	}
	arrival := func(why model.BookHeld) Arrival {
		return Arrival{Writes: true, Asks: true, WaitingBook: model.WaitingBook{Auto: &model.BookAuto{Held: why, Failures: 1}}}
	}
	for why, want := range turns {
		one := arrival(why)
		if got := one.Stage(); got != want {
			t.Errorf("%s: %s, want %s", why, got, want)
		}
		one.Change = &model.Change{Origin: model.OriginAuto} // Kontor's own, left behind
		if got := one.Stage(); got != want {
			t.Errorf("%s with a preview: %s, want %s", why, got, want)
		}
		one.Writes = false
		if got := one.Stage(); got != yours {
			t.Errorf("%s while read-only: %s", why, got)
		}
	}

	for name, c := range map[string]struct {
		why model.BookHeld
		set func(*Arrival)
	}{
		"the last scan failed":       {model.HeldScan, func(a *Arrival) { a.unscanned = true }},
		"a file cannot be read":      {model.HeldUnread, func(a *Arrival) { a.Again = true }},
		"its folder cannot be read":  {model.HeldUnread, func(a *Arrival) { a.Flaw = "no right" }},
		"no program for chapters":    {model.HeldUnread, func(a *Arrival) { a.Unchaptered = true }},
		"Audible is not asked":       {model.HeldAsk, func(a *Arrival) { a.Asks = false }},
		"no answer for a day":        {model.HeldAway, func(a *Arrival) { a.Auto.Failures = 9 }},
		"the owner edited it since":  {model.HeldNext, func(a *Arrival) { a.Draft = &model.Book{} }},
		"its import hangs":           {model.HeldNext, func(a *Arrival) { a.Open = 1 }},
		"several books, by its tags": {model.HeldNext, func(a *Arrival) { a.Mix = &Mix{} }},
	} {
		one := arrival(c.why)
		c.set(&one)
		if got := one.Stage(); got != yours {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := arrival("").Stage(); got != yours {
		t.Errorf("new: %s", got)
	}
}

// Nothing is ready before a look at the library, nor while it cannot be written.
func TestReadyWritable(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newIntake(t)
		w.fog(t)
		w.pass(t)
		w.planned(t, fogFolder, fogBook)
		stage := func(when string, want model.Stage, why Unready) {
			t.Helper()
			if got := w.arrival(t, fogFolder); got.Stage() != want || got.Unready != why {
				t.Errorf("%s: %s, %q", when, got.Stage(), got.Unready)
			}
		}
		stage("asked for just now", model.StageReady, "")
		w.restart(t)
		stage("started anew", model.StageYours, UnreadyUnchecked)
		before := w.Unsure()
		w.watched(t)
		stage("looked", model.StageReady, "")
		for name, look := range map[string]func(){
			"a scan": func() { w.scanned(t) },
			"a page": func() { w.AskRecheck(); w.idle(t) },
		} {
			w.shelves[novels].checked.Store(nil)
			look()
			stage(name, model.StageReady, "")
		}
		if w.Unsure() == before {
			t.Error("the menu keeps the old number")
		}

		must(t, os.Chmod(w.library(), 0o555))
		w.watched(t)
		stage("read-only disk", model.StageYours, UnreadyRefused)
		if got := w.Refused(); len(got) != 1 {
			t.Errorf("told %q", got)
		}
		must(t, w.shelves[novels].check(nil))
		if err := w.shelves[novels].check(change.ErrBusy); !errors.Is(err, change.ErrBusy) || len(w.Refused()) != 0 {
			t.Error("another writer says something of the library")
		}
		must(t, os.Chmod(w.library(), 0o755))
	})
}
