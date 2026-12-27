package inbox

import (
	"context"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// Two editions that match alike and are written differently, without a
// preference to tell them apart: the order of the answer must not decide (#275).
func TestEditionsTied(t *testing.T) {
	const hit = `{"id":"%","title":"Night Ferry","track-count":2}`
	hits := []string{strings.Replace(hit, "%", ferry, 1), strings.Replace(hit, "%", edition, 1)}

	for name, order := range map[string][]string{"as listed": hits, "reversed": {hits[1], hits[0]}} {
		t.Run(name, func(t *testing.T) {
			w, _ := newEars(t)
			if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
				t.Fatal(err)
			}
			other := strings.Replace(w.answers["/release/"+ferry], ferry, edition, 1)
			w.answers["/release/"+edition] = strings.Replace(other, `"JP"`, `"DE"`, 1)
			w.answers["/release"] = `{"releases":[` + strings.Join(order, ",") + `]}`
			w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			w.pass(t, time.Now().Add(time.Minute))
			if w.imported("auto/Fer") {
				t.Errorf("imported: %+v", w.row(t, "auto/Fer").Candidates)
			}
		})
	}
}

// twins knows the sound of the files from these releases, all alike.
type twins struct {
	*ears
	ids []string
}

func (s twins) Lookup(context.Context, string, time.Duration) (model.Heard, error) {
	var out model.Heard
	for _, id := range s.ids {
		out.Releases = append(out.Releases, model.HeardRelease{ID: id, Score: 0.9})
	}
	return out, nil
}

// twinWorld is newEars with a second edition of ferry, out in another country.
func twinWorld(t *testing.T, heard ...string) *waitWorld {
	t.Helper()
	w, e := newEars(t)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(w.answers["/release/"+ferry], ferry, edition, 1)
	w.answers["/release/"+edition] = strings.Replace(other, `"JP"`, `"DE"`, 1)
	w.prep.UseFingerprint(e, twins{e, heard})
	return w
}

// A search that cannot ask about the sound keeps a tie, whichever of the
// editions the wider search still guesses: auto takes neither.
func TestEditionsTiedDeaf(t *testing.T) {
	const foreign = "77777777-2222-3333-4444-555555555555"
	both := wideFerry + "," + wideEdition

	// wide is what the search by any artist finds, asked when deaf.
	for name, wide := range map[string]string{
		"both guessed":          both,
		"one of them guessed":   wideFerry,
		"the other guessed":     wideEdition,
		"another album guessed": `{"id":"` + foreign + `","title":"Other","track-count":2}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := twinWorld(t, ferry, edition)
			w.answers["/release/"+foreign] = strings.NewReplacer(ferry, foreign, "Night Ferry", "Another Album Entirely").Replace(w.answers["/release/"+ferry])
			w.files(t, "prepare/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			now := time.Now().Add(time.Minute)
			w.pass(t, now)

			w.deafen()
			w.wide = wide
			if _, err := w.db.Exec("DELETE FROM answers"); err != nil {
				t.Fatal(err)
			}
			if err := w.takeAsked(context.Background(), ask{kind: askMove, folder: "prepare/Fer", lane: autoLane}); err != nil {
				t.Fatal(err)
			}
			w.pass(t, now.Add(time.Hour))
			w.pass(t, now.Add(2*time.Hour))
			if w.imported("auto/Fer") {
				t.Error("imported")
			} else if row := w.row(t, "auto/Fer"); len(row.Candidates) == 0 || !row.Candidates[0].Tied {
				t.Errorf("no tie: %+v", row.Candidates)
			}
		})
	}
}

// An album in prepare found with two editions alike is told as found and not
// searched again: the owner chooses (W-03).
func TestEditionsTiedFound(t *testing.T) {
	w := twinWorld(t)
	w.answers["/release"] = `{"releases":[` + wideFerry + "," + wideEdition + `]}`
	var told []model.Hit
	w.OnHit(func(h model.Hit) error { told = append(told, h); return nil })
	w.files(t, "prepare/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	serve(t, w)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	if len(told) != 1 || told[0].Folder != "prepare/Fer" {
		t.Errorf("told %+v", told)
	}
	if searches := w.pass(t, now.Add(30*24*time.Hour)); searches != 0 {
		t.Errorf("asked %d times more", searches)
	}
	results, err := w.Results()
	if err != nil || len(results) != 1 || !results[0].Hit() || results[0].Sure {
		t.Errorf("%+v %v", results, err)
	}
}
