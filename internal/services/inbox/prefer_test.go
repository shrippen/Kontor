package inbox

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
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
			if err := w.takeAsked(context.Background(), ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}); err != nil {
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

const (
	earlier = "66666666-2222-3333-4444-555555555555" // an older edition of ferry
	// What the list of a release group tells of the editions.
	listedFerry   = `{"id":"` + ferry + `","media":[{"track-count":2}]}`
	listedEdition = `{"id":"` + edition + `","media":[{"track-count":2}]}`
	listedBoth    = listedFerry + "," + listedEdition
)

// forget drops the kept answers, as if they expired.
func (w *waitWorld) forget(t *testing.T) {
	t.Helper()
	if _, err := w.db.Exec("DELETE FROM answers"); err != nil {
		t.Fatal(err)
	}
}

// A tie of an earlier search of the same files stays until a search compared
// those editions anew: here one that cannot hear.
func TestTieKeptDeaf(t *testing.T) {
	for name, c := range map[string]struct {
		heard       []string
		group, wide string // of the first and of the deaf search
	}{
		"an older one guessed besides": {[]string{ferry, edition}, "", wideFerry + "," + wideEdition + `,{"id":"` + earlier + `","title":"Night Ferry","track-count":2}`},
		"one from the group is lost":   {[]string{ferry}, listedBoth, wideFerry},
	} {
		t.Run(name, func(t *testing.T) {
			w := twinWorld(t, c.heard...)
			third := strings.Replace(w.answers["/release/"+ferry], ferry, earlier, 1)
			w.answers["/release/"+earlier] = strings.NewReplacer(`"JP"`, `"FR"`, `"2018-05-04"`, `"2000"`).Replace(third)
			w.group = c.group
			w.files(t, "prepare/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			now := time.Now().Add(time.Minute)
			w.pass(t, now)

			w.prefer = settings.PreferRelease{Date: settings.DateEarliest}
			w.deafen()
			w.wide = c.wide
			w.forget(t)
			if err := w.takeAsked(context.Background(), ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}); err != nil {
				t.Fatal(err)
			}
			w.pass(t, now.Add(time.Hour))
			if w.imported("auto/Fer") {
				t.Error("imported")
			}
		})
	}
}

// A guess the group of the best release names is compared with it.
func TestGuessInGroup(t *testing.T) {
	w := twinWorld(t, ferry)
	w.group, w.wide = listedBoth, wideFerry+","+wideEdition
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	w.pass(t, time.Now().Add(time.Minute))
	if w.imported("auto/Fer") {
		t.Error("imported")
	}
}

// A tie stays when the group cannot be asked again, wherever the folder goes.
func TestTieKeptWithoutGroup(t *testing.T) {
	ctx := context.Background()
	move := ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}

	for name, c := range map[string]struct {
		folder string
		then   func(t *testing.T, w *waitWorld)
	}{
		"moved": {"prepare/Fer", func(t *testing.T, w *waitWorld) {
			must(t, w.takeAsked(ctx, move))
		}},
		"searched twice by the owner": {"auto/Fer", func(t *testing.T, w *waitWorld) {
			must(t, w.searchLocked(ctx, w.row(t, "auto/Fer")))
			w.forget(t)
			must(t, w.searchLocked(ctx, w.row(t, "auto/Fer")))
		}},
		"was shut for a moment": {"auto/Fer", func(t *testing.T, w *waitWorld) {
			row := w.row(t, "auto/Fer")
			row.Changed = time.Unix(0, 0) // as keepShut leaves it
			must(t, w.matches.Set(row))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := twinWorld(t)
			w.answers["/release"], w.group = `{"releases":[`+wideFerry+`]}`, listedBoth
			w.files(t, c.folder, 2, ferryTags("Night Ferry", "Test Duo"))
			now := time.Now().Add(time.Minute)
			w.pass(t, now)

			w.groupDown = true
			w.forget(t)
			c.then(t, w)
			w.pass(t, now.Add(time.Hour))
			if w.imported("auto/Fer") {
				t.Error("imported")
			}
		})
	}
}

// A search that cannot hear keeps the order of the one before, which holds the
// preference; a tie of releases that matched poorly is not kept.
func TestKeepEarlier(t *testing.T) {
	heard := func(id string, match float64) model.Candidate {
		return model.Candidate{ReleaseID: id, Match: match, Tracks: 2, ByFingerprint: true}
	}
	poor := heard("poor", 40)
	poor.Tied = true

	for name, c := range map[string]struct {
		before, now []model.Candidate
		seen        prepare.Seen
		best        string
	}{
		"the preferred stays first":                                {[]model.Candidate{heard("preferred", 100), heard("other", 100)}, []model.Candidate{{ReleaseID: "other", Match: 100, Tracks: 2, Wide: true}}, prepare.Seen{Unheard: true}, "preferred"},
		"a poor tie is not kept":                                   {[]model.Candidate{poor}, []model.Candidate{{ReleaseID: "right", Match: 100, Tracks: 2}}, prepare.Seen{Unheard: true}, "right"},
		"a new wish orders what it found itself without the sound": {[]model.Candidate{heard("JP", 100), heard("DE", 100)}, []model.Candidate{heard("DE", 100), heard("JP", 100)}, prepare.Seen{Unheard: true}, "DE"},
		"a new wish orders the hits, though the group is silent":   {[]model.Candidate{heard("JP", 100), heard("DE", 100)}, []model.Candidate{heard("DE", 100), heard("JP", 100)}, prepare.Seen{Ungrouped: true}, "DE"},
	} {
		c.seen.Sound.Tracks = 2
		got := keepEarlier(&model.Found{}, model.Found{Candidates: c.before}, c.now, c.seen, 95)
		if got[0].ReleaseID != c.best || got[0].Tied {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// searchAndPass is the owner's new search and the pass after it.
func (w *waitWorld) searchAndPass(t *testing.T, folder string, now time.Time) {
	t.Helper()
	w.forget(t)
	must(t, w.searchLocked(context.Background(), w.row(t, folder)))
	w.pass(t, now)
}

// A search that was complete stands for itself: the tie of before ends once
// the preference tells the editions apart, also when one of them is not loaded
// any more.
func TestTieEndsByWish(t *testing.T) {
	w := twinWorld(t)
	w.prefer = settings.PreferRelease{Date: settings.DateEarliest}
	listed := []string{listedFerry}
	for n := 1; n <= 7; n++ {
		id := fmt.Sprintf("%d0000000-2222-3333-4444-555555555555", n)
		date, country := "2018-05-04", "JP"
		if n > 5 {
			date = "2019"
		}
		if n <= 5 {
			country = "FR"
		}
		if n == 7 {
			country = "DE"
		}
		release := strings.Replace(w.answers["/release/"+ferry], ferry, id, 1)
		w.answers["/release/"+id] = strings.NewReplacer(`"JP"`, `"`+country+`"`, `"2018-05-04"`, `"`+date+`"`).Replace(release)
		listed = append(listed, fmt.Sprintf(`{"id":%q,"date":%q,"country":%q,"media":[{"track-count":2}]}`, id, date, country))
	}
	w.answers["/release"], w.group = `{"releases":[`+wideFerry+`]}`, strings.Join(listed, ",")
	w.deafen() // no keys
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	if w.imported("auto/Fer") {
		t.Fatal("imported at once")
	}

	w.prefer.Country = []string{"DE"}
	w.deafen()
	w.searchAndPass(t, "auto/Fer", now.Add(time.Hour))
	if !w.imported("auto/Fer") {
		t.Errorf("waits: %+v", w.row(t, "auto/Fer").Candidates)
	}
}

// An edition MusicBrainz names no more ties with none.
func TestTieEndsWithEdition(t *testing.T) {
	w := twinWorld(t)
	w.answers["/release"], w.group = `{"releases":[`+wideFerry+","+wideEdition+`]}`, listedBoth
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.answers["/release"], w.group = `{"releases":[`+wideFerry+`]}`, listedFerry
	w.searchAndPass(t, "auto/Fer", now.Add(time.Hour))
	if !w.imported("auto/Fer") {
		t.Errorf("waits: %+v", w.row(t, "auto/Fer").Candidates)
	}
}

// Guesses that tied, without keys for the sound, do not hold back the release
// the names find later.
func TestTieOfGuessesEnds(t *testing.T) {
	w := twinWorld(t)
	w.deafen()
	w.wide = wideFerry + "," + wideEdition
	release := strings.Replace(w.answers["/release/"+ferry], ferry, earlier, 1)
	w.answers["/release/"+earlier] = release
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.answers["/release"] = `{"releases":[{"id":"` + earlier + `","title":"Night Ferry","track-count":2}]}`
	w.searchAndPass(t, "auto/Fer", now.Add(time.Hour))
	if !w.imported("auto/Fer") {
		t.Errorf("waits: %+v", w.row(t, "auto/Fer").Candidates)
	}
}
