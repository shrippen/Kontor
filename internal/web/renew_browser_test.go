package web_test

import (
	"io"
	"net/http"
	"testing"
	"time"
)

// renewNow shows the page anew as await.js does.
const renewNow = `(async () => window.kontorShow(await (await fetch(location.href)).text(), new URL(location.href), () => () => {}))()`

// After renewals the sign is asked for by one poll, not by one more each time.
func TestRenewOneSignPollInBrowser(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stand" {
			inner.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"activity":{"running":1,"waiting":0,"label":"busy"}}`)
	})
	requests := counted(server)

	b := signedIn(t, server, "/")
	b.wait(`window.kontorShow && window.kontorLive && document.readyState === "complete"`)
	b.eval(`document.dispatchEvent(new Event("visibilitychange"))`)
	b.wait(`document.querySelector("[data-activity-sign] .pill").dataset.state === "run"`)
	for range 3 {
		b.eval(renewNow)
	}
	time.Sleep(time.Second) // the scripts of the last one are in

	before := requests.of("GET /stand")
	time.Sleep(11 * time.Second) // two askings of a busy sign
	if asked := requests.of("GET /stand") - before; asked > 3 {
		t.Errorf("%d askings in 11 s", asked)
	}
	b.eval(`document.dispatchEvent(new Event("visibilitychange"))`)
	b.wait(`document.querySelector("[data-activity-sign] .pill").dataset.state === "run"`)
	b.noErrors()
}

// After a renewal the strip of a scan still asks at once back in the tab.
func TestRenewKeepsStripInBrowser(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	busyScan(t, lib)
	server := serve(t, d, lib)
	requests := counted(server)

	b := signedIn(t, server, "/")
	b.wait(`window.kontorShow && document.querySelector(".scan-strip[data-scan]") && document.readyState === "complete"`)
	b.eval(renewNow)
	time.Sleep(time.Second) // the scripts of the new page are in
	b.eval(`window.hid = true; Object.defineProperty(document, "hidden", {get: () => window.hid}); document.dispatchEvent(new Event("visibilitychange"))`)
	time.Sleep(3 * time.Second) // the timer ran in the hidden tab
	before := requests.of("GET /stand")

	b.eval(`window.hid = false; document.dispatchEvent(new Event("visibilitychange"))`)
	time.Sleep(time.Second)
	if requests.of("GET /stand") == before {
		t.Error("back on the page, it did not ask")
	}
	b.noErrors()
}
