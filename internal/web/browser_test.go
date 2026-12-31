package web_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
)

const (
	// browserWait is how long the browser may take for one step.
	browserWait = 30 * time.Second
	// startWait is how long it may take to start: the first start of a run reads
	// it from the disk while all other packages are tested.
	startWait = 3 * time.Minute
	// phoneRow is the height a row of one line has at most, in px.
	phoneRow = 60
)

// chromeTab drives a headless, muted Chromium over its debugging pipe: JSON
// messages ended by a zero byte, so no further library is needed.
type chromeTab struct {
	t       *testing.T
	in      *os.File
	pipe    *os.File // what out reads
	out     *bufio.Reader
	session string
	dead    bool // it no longer answers
	sent    int
	// errors are the script errors and policy violations of the pages.
	errors []string
}

// demand skips the test if a program of the browser tests is missing. CI must
// not: there it fails.
func demand(t *testing.T) {
	t.Helper()
	missing := ""
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		missing = "no ffmpeg"
	}
	if chromium() == "" {
		missing = "no Chromium"
	}
	if missing == "" {
		return
	}
	if os.Getenv("CI") == "true" {
		t.Fatal(missing)
	}
	t.Skip(missing)
}

// chromium is where the browser is, empty if there is none.
func chromium() string {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if found, err := exec.LookPath(name); err == nil {
			return found
		}
	}
	return ""
}

func openChrome(t *testing.T) *chromeTab {
	t.Helper()
	program := chromium()
	read, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// No sandbox: it loads only the pages of this test, and CI has no
	// user namespaces for it.
	cmd := exec.Command(program, "--headless=new", "--mute-audio", "--no-sandbox", "--disable-gpu", "--no-first-run",
		"--autoplay-policy=no-user-gesture-required", "--window-size=1280,800", "--user-data-dir="+t.TempDir(),
		"--password-store=basic", // without a desktop it waits for a key store
		"--remote-debugging-pipe")
	cmd.ExtraFiles = []*os.File{read, write} // its 3 and 4
	cmd.Env = append(os.Environ(), "SDL_AUDIODRIVER=dummy")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	read.Close()
	write.Close()
	b := &chromeTab{t: t, in: in, pipe: out, out: bufio.NewReader(out)}
	t.Cleanup(func() {
		if b.dead {
			_ = cmd.Process.Kill()
		} else {
			b.call("Browser.close", nil)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(browserWait):
			_ = cmd.Process.Kill()
			<-done
		}
		in.Close()
		out.Close()
	})

	target := b.callIn(startWait, "Target.createTarget", map[string]any{"url": "about:blank"})["targetId"]
	b.session, _ = b.call("Target.attachToTarget", map[string]any{"targetId": target, "flatten": true})["sessionId"].(string)
	b.call("Runtime.enable", nil)
	b.call("Log.enable", nil)
	return b
}

// call sends a command and returns its result; of the events, errors are kept.
func (b *chromeTab) call(method string, params map[string]any) map[string]any {
	return b.callIn(browserWait, method, params)
}

// callIn is call with an end of its own.
func (b *chromeTab) callIn(wait time.Duration, method string, params map[string]any) map[string]any {
	b.sent++
	command := map[string]any{"id": b.sent, "method": method, "params": params}
	if b.session != "" && !strings.HasPrefix(method, "Browser.") {
		command["sessionId"] = b.session
	}
	data, err := json.Marshal(command)
	if err != nil {
		b.t.Fatal(err)
	}
	// A browser that neither reads nor answers must not hang the test.
	end := time.Now().Add(wait)
	if err := errors.Join(b.in.SetWriteDeadline(end), b.pipe.SetReadDeadline(end)); err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.in.Write(append(data, 0)); err != nil {
		b.dead = true
		b.t.Fatal(err)
	}
	for {
		line, err := b.out.ReadBytes(0)
		if err != nil {
			b.dead = true
			b.t.Fatalf("%s: %v", method, err)
		}
		var answer struct {
			ID     int
			Method string
			Params json.RawMessage
			Result map[string]any
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(line[:len(line)-1], &answer); err != nil {
			b.t.Fatal(err)
		}
		if failed(answer.Method, string(answer.Params)) {
			b.errors = append(b.errors, string(answer.Params))
		}
		if answer.ID != b.sent {
			continue
		}
		// The page went on before it answered, as after history.back().
		if answer.Error != nil && answer.Error.Message == "Inspected target navigated or closed" {
			return nil
		}
		if answer.Error != nil {
			b.t.Fatalf("%s: %s", method, answer.Error.Message)
		}
		return answer.Result
	}
}

// failed says whether an event tells of a script error or of what the policy
// of the pages refused.
func failed(method, params string) bool {
	switch method {
	case "Runtime.exceptionThrown":
		return true
	case "Log.entryAdded":
		return strings.Contains(params, "Content Security Policy")
	}
	return false
}

// eval runs an expression in the page and returns its value.
func (b *chromeTab) eval(expression string) any {
	result := b.call("Runtime.evaluate", map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true})
	value, _ := result["result"].(map[string]any)
	return value["value"]
}

// wait polls until the expression is true.
func (b *chromeTab) wait(expression string) {
	b.t.Helper()
	for end := time.Now().Add(browserWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if b.eval("Boolean("+expression+")") == true {
			return
		}
	}
	b.t.Fatalf("never: %s\npage: %v", expression, b.eval("location.href + ' | ' + document.body.innerText.slice(0, 600)"))
}

// asks counts the requests of the browser, by method and path.
type asks struct {
	mu     sync.Mutex
	counts map[string]int
}

func (a *asks) of(what string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.counts[what]
}

func counted(server *httptest.Server) *asks {
	out := &asks{counts: map[string]int{}}
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out.mu.Lock()
		out.counts[r.Method+" "+r.URL.Path]++
		out.mu.Unlock()
		inner.ServeHTTP(w, r)
	})
	return out
}

// seconds is where the bar says the track is.
const seconds = `(() => { const [m, s] = document.querySelector("#player output").textContent.split(" ")[0].split(":"); return 60 * m + Number(s) })()`

// plays waits until what plays has moved on by two seconds.
func (b *chromeTab) plays() {
	b.t.Helper()
	from, _ := b.eval(seconds).(float64)
	b.wait(seconds + " >= " + strconv.Itoa(int(from)+2))
}

// TestPlayerInBrowser plays, moves around and back, and sends a form, all
// without the page being loaded anew.
func TestPlayerInBrowser(t *testing.T) {
	demand(t)
	server, _, dir := soundSite(t)
	requests := counted(server)
	b := openChrome(t)
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})

	album := server.URL + "/album/" + "Cy/Tones%20&%20more"
	b.call("Page.navigate", map[string]any{"url": album})
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`window.loadedOnce = true; document.querySelector("[data-queue]").click()`)
	b.plays()
	b.wait(`document.querySelector("tr[aria-current=true] [data-play='0']")`)
	b.iconIs("pause", 0)
	b.iconIs("play", 1)
	b.oneLineRows(album)

	// Another page: the same document, the sound goes on. It has folds, so
	// Kante's script comes along.
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector(".cover-wall")`)
	b.wait(`window.loadedOnce && window.Kante && document.documentElement.classList.contains("js")`)
	b.wait(`document.activeElement.id === "view"`)
	b.plays()

	// Back: the album again, its track marked.
	b.eval(`history.back()`)
	b.wait(`location.pathname.startsWith("/album/") && document.querySelector("tr[aria-current=true] [data-play='0']")`)
	b.wait(`window.loadedOnce`)
	b.plays()

	// A form by POST is sent exactly once, a double click too.
	b.eval(`document.querySelector(".nav-links a[href='/wartung']").click()`)
	b.wait(`location.pathname === "/wartung" && document.querySelector("main a[href='/wartung/zugang']")`)
	b.eval(`document.querySelector("main a[href='/wartung/zugang']").click()`)
	b.wait(`document.querySelector("input[name=name]")`)
	b.eval(`const i = document.querySelector("input[name=name]"); i.value = "one"; const send = i.form.querySelector("button"); send.click(); send.click()`)
	b.wait(`document.querySelector("main .callout code")`)
	b.plays()
	b.wait(`window.loadedOnce && location.pathname === "/wartung/zugang"`)
	if got := requests.of("POST /wartung/zugang"); got != 1 {
		t.Errorf("POST sent %d times", got)
	}

	// What an old page asked for again and again ends with it.
	b.eval(`document.querySelector("main").insertAdjacentHTML("beforeend", '<div data-scan="/polled" data-lost=""><div class="progress-bar"><i></i></div><span data-scan-text></span><a data-scan-reload hidden></a></div>');
		const s = document.createElement("script"); s.src = "/static/kontor.js"; document.body.append(s)`)
	b.wait(`document.querySelector("[data-scan]").dataset.asked`)
	b.eval(`document.querySelector(".nav-brand").click()`)
	b.wait(`location.pathname === "/"`)
	time.Sleep(3 * time.Second) // it asks every two
	if got := requests.of("GET /polled"); got != 0 {
		t.Errorf("the old page still asks: %d", got)
	}

	// The key P is heard once, however many pages were shown.
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", {key: "p", bubbles: true}))`)
	b.wait(`document.querySelector("#player [data-icon=pause]").hidden`)

	// Every page of the menu, and back again, without an error.
	for _, path := range []string{"/eingang", "/verlauf", "/wartung", "/neues", "/bibliothek", "/"} {
		b.eval(`document.querySelector("nav a[href='` + path + `']").click()`)
		b.wait(`location.pathname === "` + path + `" && !document.getElementById("view").hasAttribute("aria-busy")`)
	}
	b.eval(`history.go(-3)`)
	b.wait(`location.pathname === "/wartung" && window.loadedOnce`)

	playsConverted(b, album, dir, plainTrack)
	for _, told := range b.errors {
		t.Error(told)
	}
}

// key sends a key to what has the focus, as a keyboard does; ctrl with it.
func (b *chromeTab) key(name string, code int, ctrl bool) {
	b.t.Helper()
	params := map[string]any{"type": "keyDown", "key": name, "windowsVirtualKeyCode": code}
	if name == "Enter" {
		params["text"] = "\r"
	}
	if ctrl {
		params["modifiers"] = 2
	}
	b.call("Input.dispatchKeyEvent", params)
	params["type"] = "keyUp"
	delete(params, "text")
	b.call("Input.dispatchKeyEvent", params)
}

// TestQuickInBrowser opens the search from anywhere, types, moves, opens a hit
// and closes it, while a track plays on.
func TestQuickInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := soundSite(t)
	b := openChrome(t)
	b.german()
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})

	b.call("Page.navigate", map[string]any{"url": server.URL + "/album/Cy/Tones%20&%20more"})
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`window.loadedOnce = true; document.querySelector("[data-queue]").click()`)
	b.plays()

	// Ctrl+K opens it; Esc closes it and the focus is back.
	const isOpen = `document.getElementById("quick").open`
	b.eval(`document.querySelector(".nav-brand").focus()`)
	b.key("k", 'K', true)
	b.wait(isOpen + ` && document.activeElement.id === "quick-q"`)
	b.key("Escape", 27, false)
	b.wait(`!` + isOpen + ` && document.activeElement.className === "nav-brand"`)

	// Typing brings hits, the first marked and their number said.
	b.key("k", 'K', true)
	b.call("Input.insertText", map[string]any{"text": "e"})
	const marked = `document.getElementById(document.getElementById("quick-q").getAttribute("aria-activedescendant"))`
	b.wait(marked + `?.getAttribute("aria-selected") === "true"`)
	b.wait(`/\d/.test(document.getElementById("quick-said").textContent)`)
	b.wait(marked + `.id === "quick-0"`)
	b.key("ArrowDown", 40, false)
	b.wait(marked + `.id === "quick-1"`)
	b.key("ArrowUp", 38, false)
	b.key("ArrowUp", 38, false) // round to the last
	b.wait(marked + ` === [...document.querySelectorAll("#quick-list [role=option]")].pop()`)

	// Many hits on a low screen scroll below the field, which stays.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 320, "deviceScaleFactor": 1, "mobile": true})
	b.key("ArrowUp", 38, false)
	b.key("ArrowUp", 38, false)
	b.wait(`document.getElementById("quick-list").scrollTop > 0 && document.getElementById("quick-q").getBoundingClientRect().top >= 0`)
	b.call("Emulation.clearDeviceMetricsOverride", nil)

	// Enter right after typing opens the hit of the whole text, in place.
	b.eval(`const q = document.getElementById("quick-q"); q.value = ""; q.dispatchEvent(new Event("input", {bubbles: true}))`)
	b.call("Input.insertText", map[string]any{"text": "verlauf"})
	b.key("Enter", 13, false)
	b.wait(`location.pathname === "/verlauf" && window.loadedOnce`)
	b.wait(`!` + isOpen + ` && document.activeElement.id === "view"`)
	b.plays()

	// The button in the head opens it too, on a phone as well.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
	b.eval(`document.querySelector("[data-quick]").click()`)
	b.wait(isOpen)
	b.eval(`document.querySelector("[data-quick-close]").click()`)
	b.wait(`!` + isOpen + ` && location.pathname === "/verlauf"`)
	for _, told := range b.errors {
		t.Error(told)
	}
}

// playsConverted plays what has to be converted, seeks in it, says when a
// file has gone, and leaves the browser to itself once the bar is closed.
func playsConverted(b *chromeTab, album, dir, gone string) {
	b.t.Helper()
	// A converted track plays, and is sought by a new start.
	b.call("Page.navigate", map[string]any{"url": album})
	b.wait(`document.querySelector("[data-play='1']") && !document.querySelector("#player").hidden && !document.querySelector("[data-play='1']").hidden`)
	b.eval(`window.loadedOnce = true; document.querySelector("[data-play='1']").click()`)
	b.plays()
	b.eval(`const r = document.querySelector("#player input"); r.value = 20; r.dispatchEvent(new Event("input")); r.dispatchEvent(new Event("change"))`)
	b.wait(seconds + ` >= 22`)

	// A file that has gone is said to be.
	if err := os.Remove(filepath.Join(dir, gone)); err != nil {
		b.t.Fatal(err)
	}
	b.eval(`document.querySelector("[data-play='0']").click()`)
	b.wait(`document.querySelector("#player [data-status]").textContent.includes("fehlt") || document.querySelector("#player [data-status]").textContent.includes("missing")`)

	// Closed, the browser loads pages itself again.
	b.eval(`document.querySelector("#player [data-do=close]").click()`)
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector(".cover-wall") && !window.loadedOnce`)
}

// iconIs fails unless the button of that track shows this sign.
func (b *chromeTab) iconIs(sign string, track int) {
	b.t.Helper()
	shown := `[...document.querySelectorAll("[data-play='` + strconv.Itoa(track) + `'] [data-icon]")].filter((i) => !i.hidden).map((i) => i.dataset.icon).join()`
	if got := b.eval(shown); got != sign {
		b.t.Errorf("track %d shows %q, want %q", track, got, sign)
	}
}

// oneLineRows fails if the button makes the rows of a phone higher: it takes
// the place of the number, which stays for screen readers.
func (b *chromeTab) oneLineRows(album string) {
	b.t.Helper()
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
	defer b.call("Emulation.clearDeviceMetricsOverride", nil)

	row := `document.querySelector("[data-play='0']").closest("tr")`
	if got, _ := b.eval(row + `.offsetHeight`).(float64); got > phoneRow {
		b.t.Errorf("row of %v px on a phone", got)
	}
	// Nor wider than the table is without the buttons.
	wider := `(() => { const t = document.querySelector("main table"), w = () => t.querySelector("th").offsetWidth;
		const shown = w(); t.querySelectorAll("[data-play]").forEach((b) => b.hidden = true);
		const without = w(); t.querySelectorAll("[data-play]").forEach((b) => b.hidden = false); return shown - without })()`
	if got, _ := b.eval(wider).(float64); got > 0 {
		b.t.Errorf("the buttons widen the numbers by %v px", got)
	}

	number := row + `.querySelector("[data-number]")`
	if b.eval(number+` && `+number+`.textContent === "1" && `+number+`.offsetWidth <= 1`) != true {
		b.t.Error("the number is not left for screen readers alone")
	}
}
