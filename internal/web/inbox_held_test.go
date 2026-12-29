package web_test

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	sorryText   = `(document.querySelector("#view [data-sorry]")?.textContent ?? "")`
	sorryUnsure = `Die Antwort ließ sich hier nicht zeigen`
	previewPath = "/eingang/vorschau"
	storePath   = "/eingang/einlagern"
)

// asking sends what a row asks, after loaded was noted: a later load drops it.
func heldAsking(b *chromeTab, row, button string) {
	b.wait(row)
	b.wait(pageReady)
	b.eval(`window.loadedOnce = true; ` + row + `.querySelector("details.actions").open = true; ` + row + `.querySelector('` + button + `').click()`)
}

func showPlayer(b *chromeTab, on bool) {
	if on {
		b.eval(`document.getElementById("player").hidden = false`)
	}
}

// inPlayer runs a case with the bar of the player closed and open.
func inPlayer(t *testing.T, run func(t *testing.T, on bool)) {
	demand(t)
	t.Run("closed", func(t *testing.T) { run(t, false) })
	t.Run("playing", func(t *testing.T) { run(t, true) })
}

func sentOnce(t *testing.T, requests *asks, path string) {
	t.Helper()
	time.Sleep(time.Second) // a second sending would be on its way
	if got := requests.of("POST " + path); got != 1 {
		t.Errorf("POST %s sent %d times", path, got)
	}
}

// A refused form of a row is said in the page: what was typed stays, and it is
// not sent again.
func TestInboxRowRefused(t *testing.T) {
	inPlayer(t, func(t *testing.T, on bool) {
		server, in := typedInbox(t)
		watching(t, in)
		requests := counted(server)
		b := signedIn(t, server, "/eingang")
		const address, source = typedRow + `.querySelector("input[name=other]")`, typedRow + `.querySelector("input[name=source]")`

		b.wait(source)
		showPlayer(b, on)
		b.eval(address + `.value = "unsinn"; ` + source + `.value = "https://typed.test/x"`)
		heldAsking(b, typedRow, "[data-preview]")

		b.wait(sorryText + `.includes("` + sorryUnsure + `") && ` + sorryText + `.split("—").length > 1`)
		b.wait(`window.loadedOnce && ` + address + `.value === "unsinn" && ` + source + `.value === "https://typed.test/x"`)
		sentOnce(t, requests, previewPath)
		b.noErrors()
	})
}

// A refusal that comes after the list was renewed is said all the same.
func TestInboxRowRefusedLate(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	requests := counted(server)
	release := refuseFirst(t, server, previewPath)
	b := signedIn(t, server, "/eingang")

	heldAsking(b, liveRow, "[data-preview]")
	b.eval(`window.shown = ` + liveRow + `.querySelector("form")`)
	if got := post(t, server, previewPath, url.Values{"folder": {"bootleg/Many"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	b.wait(`!window.shown.isConnected`)
	release()

	b.wait(sorryText + `.includes("Abgelehnt im Test")`)
	b.wait(`window.loadedOnce`)
	time.Sleep(time.Second)
	// The row's was refused before it was counted: the one is the test's.
	if got := requests.of("POST " + previewPath); got != 1 {
		t.Errorf("POST sent %d times", got)
	}
	b.noErrors()
}

// refuseFirst holds back the first POST of path and then refuses it.
func refuseFirst(t *testing.T, server *httptest.Server, path string) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	var taken atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != path || !taken.CompareAndSwap(false, true) {
			inner.ServeHTTP(w, r)
			return
		}
		<-gate
		http.Error(w, "Abgelehnt im Test", http.StatusConflict)
	})
	t.Cleanup(func() { close(gate) })
	return func() { gate <- struct{}{} }
}

// loseAnswer has the server do what is sent to path, and the connection break
// in the headers of the answer: cut off before them, the browser would send
// it again by itself.
func loseAnswer(server *httptest.Server, path string) {
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != path {
			inner.ServeHTTP(w, r)
			return
		}
		inner.ServeHTTP(httptest.NewRecorder(), r)
		conn, out, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		_, _ = io.WriteString(out, "HTTP/1.1 200 OK\r\nContent-Ty")
		_ = out.Flush()
		_ = conn.Close()
	})
}

// With the answer lost the page says that the outcome is unknown and fetches
// the list, which shows it; nothing is sent again.
func TestInboxRowAnswerLost(t *testing.T) {
	inPlayer(t, func(t *testing.T, on bool) {
		server, in := inboxWith(t)
		watching(t, in)
		requests := counted(server)
		loseAnswer(server, storePath)
		b := signedIn(t, server, "/eingang")

		b.wait(liveRow)
		showPlayer(b, on)
		heldAsking(b, liveRow, "[data-preview]")
		b.wait(liveRow + `.querySelector('form[action="` + storePath + `"]')`)
		b.eval(liveRow + `.querySelector('form[action="` + storePath + `"] button').click()`)

		b.wait(sorryText + `.includes("` + sorryUnsure + `")`)
		b.wait(liveRow + `?.dataset.doing === "stored"`)
		b.wait(`window.loadedOnce`)
		sentOnce(t, requests, storePath)
		b.noErrors()
	})
}

// Signed out, what a row asks leads to the sign-in, once.
func TestInboxRowSignedOut(t *testing.T) {
	inPlayer(t, func(t *testing.T, on bool) {
		server, in := inboxWith(t)
		watching(t, in)
		requests := counted(server)
		b := signedIn(t, server, "/eingang")

		b.wait(liveRow)
		showPlayer(b, on)
		b.call("Network.clearBrowserCookies", nil)
		heldAsking(b, liveRow, "[data-preview]")

		b.wait(`location.pathname === "/anmelden"`)
		sentOnce(t, requests, previewPath)
		b.noErrors()
	})
}

// A click while the list is being asked for is answered right after that, not
// with the next look.
func TestInboxRowAsksAgain(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	requests := counted(server)
	asked, answer := answerLate(t, server, "/eingang/stand")
	release := hold(t, in)
	defer release()
	b := signedIn(t, server, "/eingang")

	b.wait(liveRow)
	awaited(t, asked)
	heldAsking(b, liveRow, "[data-preview]")
	for requests.of("POST "+previewPath) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(time.Second)
	answer()

	since := time.Now()
	b.wait(liveRow + `?.dataset.doing === "preview"`)
	if took := time.Since(since); took > 5*time.Second {
		t.Errorf("shown after %v", took)
	}
	b.noErrors()
}

// answerLate has the first answer of path made at once and sent only when the
// returned function is called, as over a slow line.
func answerLate(t *testing.T, server *httptest.Server, path string) (asked chan struct{}, answer func()) {
	t.Helper()
	asked, gate := make(chan struct{}), make(chan struct{})
	answer = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(answer)
	var taken atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || !taken.CompareAndSwap(false, true) {
			inner.ServeHTTP(w, r)
			return
		}
		made := httptest.NewRecorder()
		inner.ServeHTTP(made, r)
		close(asked)
		<-gate
		maps.Copy(w.Header(), made.Header())
		w.WriteHeader(made.Code)
		_, _ = w.Write(made.Body.Bytes())
	})
	return asked, answer
}
