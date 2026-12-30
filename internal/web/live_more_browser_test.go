package web_test

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// gatedJoiner joins once the gate opens.
type gatedJoiner struct {
	books.Joiner
	gate chan struct{}
}

func (g gatedJoiner) Join(ctx context.Context, parts []ffmpeg.Part, chapters []model.Chapter, to string, progress func(time.Duration)) error {
	select {
	case <-g.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	return g.Joiner.Join(ctx, parts, chapters, to, progress)
}

// The undo waits; the page shows by itself how it ended, here why it failed.
func TestUndoRenewsInBrowser(t *testing.T) {
	demand(t)
	d := testkit.Database(t)
	in, release := heldChanges(t, d)
	server := sites[in]
	if got := post(t, server, "/verlauf/1/zuruecknehmen", map[string][]string{"confirm": {"1"}}, "same-origin"); got != 303 {
		t.Fatalf("undo: %d", got)
	}
	b := signedIn(t, server, "/verlauf/1")
	b.wait(`document.querySelector("#view [data-await]") && window.kontorShow`)
	b.eval(`window.loadedOnce = true`)

	release()
	b.wait(`!document.querySelector("#view [data-await]")`)
	b.wait(`window.loadedOnce && document.querySelector("#view").textContent.includes("Hat nicht geklappt")`)
	b.noErrors()
}

// A run that is over shows its result by itself; while something is typed the
// link offers it, and the button that stops the run is gone either way.
func TestRunRenewsInBrowser(t *testing.T) {
	demand(t)
	server, _ := discoverWorld(t, annID, deezerOnly)
	b := signedIn(t, server, "/entdecken")
	b.wait(`window.kontorShow`)
	// A run that is over, as the pages of the runs have it.
	strip := func(typed string) {
		b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", '<section id="run" data-scan="/stand" data-done="Fertig." data-lost="" data-of=""><div class="progress-bar"><i></i></div><span data-scan-text></span> <a href="/entdecken" data-scan-reload hidden>neu</a><form><button>stop</button></form></section>` + typed + `');
			for (const src of ["live", "focus", "replacepage", "kontor"]) {
				const s = document.createElement("script"); s.src = "/static/" + src + ".js"; s.async = false; document.body.append(s)
			}`)
	}
	b.eval(`window.loadedOnce = true`)
	strip("")
	b.wait(`!document.getElementById("run") && window.loadedOnce`)

	strip(`<input id=typed>`)
	b.eval(`document.getElementById("typed").value = "half"`)
	b.wait(`!document.querySelector("#run [data-scan-reload]").hidden`)
	b.wait(`document.querySelector("#run form").hidden && document.getElementById("typed").value === "half"`)
	b.noErrors()
}

// The preview of a book is ready: "Einlagern" comes by itself, the page stays
// where it was. What was typed meanwhile is kept, and a button offers the rest.
func TestArrivalRenewsInBrowser(t *testing.T) {
	demand(t)
	for _, typed := range []bool{false, true} {
		a := newArrivals(t)
		gate := make(chan struct{})
		program, err := ffmpeg.New(ffmpeg.Program)
		if err != nil {
			t.Fatal(err)
		}
		a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: gatedJoiner{program, gate}})
		a.serve(t)

		b := openChrome(t)
		b.german()
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 700, "deviceScaleFactor": 1, "mobile": true})
		b.visit(a.server, arrivalAt("", "auto/Audiobooks/Sea"))
		const button = `document.querySelector("#ziel button[form=buch]:not([formaction])")`
		b.wait(button + ` && document.readyState === "complete"`)
		b.eval(`document.querySelector("input[name=autoren]").value = "Ann"; ` + button + `.scrollIntoView({block: "center", behavior: "instant"}); window.before = scrollY`)
		y, _ := b.eval(`window.before`).(float64)
		b.eval(button + `.click()`)
		b.wait(`document.querySelector("#ziel [data-scan]") && document.readyState === "complete"`)
		b.wait(`scrollY > 0 && Math.abs(scrollY - ` + strconv.Itoa(int(y)) + `) < 200`)
		b.eval(`window.loadedOnce = true`)

		const stop = `document.querySelector("#ziel button[formaction$=abbrechen]")`
		if typed {
			b.eval(`document.querySelector("input[name=titel]").value = "half a ti"`)
			close(gate)
			b.wait(`!document.querySelector("#ziel [data-scan-reload]").hidden && ` + stop + `.hidden`)
			b.wait(`document.querySelector("input[name=titel]").value === "half a ti"`)
		} else {
			close(gate)
			b.wait(`document.querySelector("#ziel button[formaction$=einlagern]") && !` + stop + ` && !document.querySelector("#ziel [data-scan]")`)
			b.wait(`window.loadedOnce && scrollY > 0`)
			b.wait(`(() => { const r = document.querySelector("#ziel button[formaction$=einlagern]").getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight })()`)
		}
		b.noErrors()
	}
}

// A long title of a further volume wraps.
func TestVolumeTitleInBrowser(t *testing.T) {
	demand(t)
	server, _ := discoverWorld(t, annID, deezerOnly)
	b := signedIn(t, server, "/entdecken")
	b.wait(`document.readyState === "complete" && document.querySelector("#view")`)
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", '<div class="strip-covers is-wide"><a class="cover"><b id="volume">A very long title of a volume that does not fit in one line at all</b></a></div>')`)
	if got := b.eval(`getComputedStyle(document.getElementById("volume")).whiteSpace`); got != "normal" {
		t.Errorf("white-space %v", got)
	}
	b.noErrors()
}

// Audible answers by itself, in view; while something is typed the page's own
// button offers it.
func TestArrivalAnswerInBrowser(t *testing.T) {
	demand(t)
	for _, typed := range []bool{false, true} {
		a := newArrivals(t)
		a.serve(t)
		shop := a.ask(t)
		shop.hold = make(chan struct{})
		release := sync.OnceFunc(func() { close(shop.hold) })
		t.Cleanup(release) // a failed wait must not leave the search hanging

		b := signedIn(t, a.server, arrivalAt("", fogArrival))
		const search = `document.querySelector("#audible button[formaction$=suchen]")`
		const found = `document.querySelector("input[name=treffer], button[name=treffer]")`
		b.wait(search + ` && document.readyState === "complete"`)
		b.eval(search + `.click()`)
		b.wait(`document.querySelector("#audible [data-await]") && document.readyState === "complete" && window.kontorShow && window.kontorLive`)
		b.eval(`window.loadedOnce = true`)
		if typed {
			b.eval(`document.querySelector("input[name=titel]").value = "half a ti"`)
			release()
			b.wait(`!document.querySelector("#audible [data-await-stale]").hidden`)
			b.wait(`document.querySelector("input[name=titel]").value === "half a ti" && !` + found)
		} else {
			release()
			b.wait(`window.loadedOnce && !document.querySelector("#audible [data-await]") && ` + found)
		}
		b.noErrors()
	}
}
