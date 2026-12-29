package web_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/discover"
)

// pollGap is longer than the wait between two askings.
const pollGap = 3 * time.Second

// gatedSource answers once the gate opens.
type gatedSource struct {
	nobody
	gate chan struct{}
}

func (g gatedSource) Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error) {
	select {
	case <-g.gate:
	case <-ctx.Done():
	}
	return g.nobody.Similar(ctx, artist)
}

// searching serves the discoveries while their search runs, with something put
// aside to unfold.
func searching(t *testing.T) (*httptest.Server, chan struct{}) {
	t.Helper()
	gate := make(chan struct{})
	server, d := discoverWorld(t, annID, discover.Named{Name: model.ServiceDeezer, Source: gatedSource{gate: gate}})
	if err := repos.NewDiscover(d).Hide(model.Hidden{Kind: model.HiddenArtist, ID: boID, Name: "Cy"}); err != nil {
		t.Fatal(err)
	}
	sent(t, server, "/entdecken/suchen", nil)
	return server, gate
}

const (
	waitShown  = `document.querySelector("#view [data-await]")`
	foldButton = `document.querySelector("#view details button")`
)

// The result comes without a load; an open fold stays open, the focus on its
// button, and then nothing more is asked.
func TestAwaitRenewsInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	asked := counted(server)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	b.eval(`window.loadedOnce = true; document.querySelector("#view details summary").click()`)
	b.wait(`(` + foldButton + `.focus(), document.activeElement === ` + foldButton + `)`)

	close(gate)
	b.wait(`!` + waitShown)
	b.wait(`document.querySelector("[data-renewed]").textContent.startsWith("Der Auftrag ist fertig")`)
	b.wait(`window.loadedOnce && document.querySelector("#view details").open && document.activeElement === ` + foldButton)

	before := asked.of("GET /entdecken")
	b.eval(look)
	time.Sleep(pollGap)
	if after := asked.of("GET /entdecken"); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}
	b.noErrors()
}

// What was typed stays: a button offers the result, and nothing more is asked.
func TestAwaitKeepsTypedInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	asked := counted(server)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorLive`)
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", "<input id=typed>"); document.getElementById("typed").value = "half a wo"`)

	close(gate)
	b.wait(`!document.querySelector("[data-await-stale]").hidden`)
	b.wait(`document.getElementById("typed").value === "half a wo" && ` + waitShown + `.hidden`)

	before := asked.of("GET /entdecken")
	b.eval(look)
	time.Sleep(pollGap)
	if after := asked.of("GET /entdecken"); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}

	b.eval(`document.querySelector("[data-await-stale] a").click()`)
	b.wait(`!document.getElementById("typed") && !` + waitShown)
	b.noErrors()
}
