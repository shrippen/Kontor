package web_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

const pickAction = originalsPage + "/auswahl"

// ticked are the values of the boxes of the page that are ticked.
func ticked(t *testing.T, s originalsSite, path string) (boxes int, out []string) {
	t.Helper()
	_, body := get(t, s.server, path, "de")
	for piece := range strings.SplitSeq(body, `<input type="checkbox" name="buch" value="`) {
		value, rest, found := strings.Cut(piece, `"`)
		if !found || strings.HasPrefix(value, "<") {
			continue
		}
		boxes++
		if strings.HasPrefix(rest, " checked") {
			out = append(out, html.UnescapeString(value))
		}
	}
	return boxes, out
}

// Of more than one page only what is ticked there is asked about, and the form
// of the question holds no more.
func TestOriginalsPickPaged(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	for i := range 250 {
		s.stored(t, fmt.Sprintf("Book %04d", i), time.Hour+time.Duration(i)*time.Minute, 0, model.CheckPassed)
	}
	says(t, s.server, originalsPage, "Bereit (250)", "1–200 von 250. Der Knopf nimmt nur, was auf dieser Seite angehakt ist.", `name="confirm" value="" data-count="%s in den Papierkorb"`)

	boxes, values := ticked(t, s, originalsPage)
	if boxes != 200 || len(values) != 200 {
		t.Fatalf("%d boxes, %d ticked", boxes, len(values))
	}
	if boxes, values := ticked(t, s, originalsPage+"?haken=keine"); boxes != 200 || len(values) != 0 {
		t.Errorf("none: %d boxes, %d ticked", boxes, len(values))
	}
	ask := asked(t, s.server, pickAction, url.Values{"buch": values})
	if got := ask.form["buch"]; len(got) != 200 || ask.action != pickAction || ask.leave != originalsPage {
		t.Errorf("%d in the question, to %s", len(got), ask.action)
	}
	_, body := postBody(t, s.server, pickAction, url.Values{"buch": values})
	for _, want := range []string{"200 Originale in den Papierkorb legen?", "Book 0199", "wird kopiert"} {
		if !strings.Contains(body, want) {
			t.Errorf("the question lacks %q", want)
		}
	}
	if strings.Contains(body, "Book 0200") {
		t.Error("the question names more than was ticked")
	}
}

// The question about a whole page of 1000 originals answers within the budget.
func TestSpeedOriginalsPick(t *testing.T) {
	skipRaced(t)

	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	for i := range 1000 {
		s.stored(t, fmt.Sprintf("Book %04d", i), time.Hour+time.Duration(i)*time.Minute, 0, model.CheckPassed)
	}
	_, values := ticked(t, s, originalsPage)
	timed(t, s.server, originalsPage+"?seite=4")

	start := time.Now()
	ask := asked(t, s.server, pickAction, url.Values{"buch": values})
	if took := time.Since(start); took > 300*time.Millisecond || len(ask.form["buch"]) != 200 {
		t.Errorf("%d asked about in %v", len(ask.form["buch"]), took)
	}
}

// Foreign, double and outdated values are never asked about.
func TestOriginalsPickForeign(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	s.stored(t, "Sea", 2*time.Hour, 0, model.CheckPassed)
	_, values := ticked(t, s, originalsPage)

	other, err := url.ParseQuery(values[1])
	if err != nil {
		t.Fatal(err)
	}
	other.Set("gesehen", "old")
	form := url.Values{"buch": {values[0], values[0], "name=Nowhere", "%zz", other.Encode()}}
	ask := asked(t, s.server, pickAction, form)
	if got := ask.form["buch"]; len(got) != 1 || got[0] != values[0] {
		t.Errorf("the question holds %q", got)
	}
	_, body := postBody(t, s.server, pickAction, form)
	for _, want := range []string{"Ein Original in den Papierkorb legen?", "Bleiben liegen: 2", "Dieses Original gibt es nicht mehr", "Seit der Prüfung"} {
		if !strings.Contains(body, want) {
			t.Errorf("the question lacks %q", want)
		}
	}
	_, body = postBody(t, s.server, pickAction, url.Values{"buch": {other.Encode()}})
	if !strings.Contains(body, "Nichts davon ist mehr bereit") || strings.Contains(body, `name="confirm"`) {
		t.Error("nothing to agree to")
	}

	// Nothing ticked.
	status, to := postLocation(t, s.server, pickAction, url.Values{})
	if status != http.StatusSeeOther || to != originalsPage+"?grund=nonepicked&haken=keine" {
		t.Errorf("%d to %s", status, to)
	}
	says(t, s.server, to, "Nichts ausgewählt.")
}

func TestOriginalsRunReadOnly(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readOnly, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	if boxes, _ := ticked(t, s, originalsPage); boxes != 0 {
		t.Errorf("%d boxes", boxes)
	}
	status, to := postLocation(t, s.server, pickAction, url.Values{"buch": {"name=Fog"}, "confirm": {"1"}})
	if status != http.StatusSeeOther || to != originalsPage+"?grund=readonly" {
		t.Errorf("%d to %s", status, to)
	}
	says(t, s.server, to, "Zurzeit ändert Kontor nichts.")
}

// A form of another site changes nothing.
func TestOriginalsRunCrossSite(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	for _, path := range []string{pickAction, originalsPage + "/anhalten", originalsPage + "/zuruecknehmen"} {
		if status := post(t, s.server, path, url.Values{"confirm": {"1"}}, "https://evil.example"); status != http.StatusForbidden {
			t.Errorf("%s: %d", path, status)
		}
	}
}

// From the ticks over the question to taking the run back, also from the
// history.
func TestOriginalsRunAndBack(t *testing.T) {
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s := fogSite(t, program)
	original := filepath.Join(s.folders[model.RootBackup], "Fog/1.mp3")
	shows := func(text string) {
		t.Helper()
		until(t, func() bool { _, body := get(t, s.server, originalsPage, "de"); return strings.Contains(body, text) })
	}
	post(t, s.server, originalsPage+"/pruefen", nil, "")
	shows("Bereit (1)")

	_, values := ticked(t, s, originalsPage)
	there := func() bool { _, err := os.Stat(original); return err == nil }
	asked(t, s.server, pickAction, url.Values{"buch": values}).yes(t, s.server, func() bool { return !there() })
	shows("Letzter Durchgang: 1 von 1 weggeräumt.")
	says(t, s.server, originalsPage, "Alle dieses Durchgangs zurücknehmen (1)")
	says(t, s.server, originalsPage+"/stand?lauf", `"running":false,"read":1,"total":1,"err":""`)

	// The button of the history leads to the originals, as after a restart.
	_, body := get(t, s.server, "/verlauf/1", "de")
	_, rest, found := strings.Cut(body, `name="durchgang" value="`)
	run, _, _ := strings.Cut(rest, `"`)
	if !found {
		t.Fatal("no button in the history")
	}
	ask := asked(t, s.server, "/hoerbuecher/"+shelfName+"/wartung/zuruecknehmen", url.Values{"durchgang": {run}})
	if ask.action != originalsPage+"/zuruecknehmen" {
		t.Fatal(ask.action)
	}
	ask.yes(t, s.server, there)
	shows("Durchgang zurückgenommen: 1 von 1.")
}

// While a run goes on nothing can be moved: the check is the yellow button.
func TestOriginalsYellowRunning(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readWrite, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	hold := func(ctx context.Context) error { <-ctx.Done(); return nil }
	if err := s.fixes.Add(jobs.Job{Kind: "test", Run: hold}); err != nil {
		t.Fatal(err)
	}
	_, values := ticked(t, s, originalsPage)
	post(t, s.server, pickAction, url.Values{"buch": values, "confirm": {"1"}}, "")
	says(t, s.server, originalsPage, "Bereit (1)", `data-scan="/wartung/originale/stand?lauf"`, `class="btn btn-accent">Prüfen<`)
}

// One button of the page is yellow: that for the trash if something is ready,
// else the check.
func TestOriginalsOneYellow(t *testing.T) {
	const check, outlined = `class="btn btn-accent">Prüfen<`, `class="btn btn-outline">Prüfen<`
	for mode, ready := range map[writing]string{readWrite: outlined, readOnly: check} {
		s := originalsPages(t, waitingDecoder{}, mode, nil)
		says(t, s.server, originalsPage, check)
		for i := range 250 {
			s.stored(t, fmt.Sprintf("Book %04d", i), time.Hour+time.Duration(i)*time.Minute, 0, model.CheckPassed)
		}
		_, body := get(t, s.server, originalsPage, "de")
		yellow := strings.Count(body, "btn-accent")
		if !strings.Contains(body, ready) || yellow != 1 {
			t.Errorf("%s: %d yellow", mode, yellow)
		}
	}
}
