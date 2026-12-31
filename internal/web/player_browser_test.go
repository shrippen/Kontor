package web_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The audio of player.js is in no page: this keeps it where a test sees it.
const keepAudio = `{ const Real = Audio; window.Audio = function () { return window.heard = new Real() } }`

const (
	barArtist = `document.querySelector("#player [data-artist]").textContent`
	// barCover is true while a loaded picture is seen in the bar.
	barCover = `(() => { const i = document.querySelector("#player [data-cover] img"); return !!i && i.complete && i.naturalWidth > 0 && i.getBoundingClientRect().width > 0 })()`
	noCover  = `document.querySelector("#player [data-cover]").getBoundingClientRect().width === 0`
	volume   = `document.querySelector("#player [data-volume]")`
	mute     = "#player [data-do=mute]"
)

func (b *chromeTab) turn(to string) {
	b.t.Helper()
	b.eval(`(() => { const r = ` + volume + `; r.value = ` + to + `; r.dispatchEvent(new Event("input")); r.dispatchEvent(new Event("change")) })()`)
}

// heardAt waits for the loudness of the audio and what the slider shows.
func (b *chromeTab) heardAt(muted, level, shown string) {
	b.t.Helper()
	b.wait(`heard.muted === ` + muted + ` && Math.abs(heard.volume - ` + level + `) < 0.001 && ` + volume + `.value === "` + shown + `"`)
	b.wait(`document.querySelector("` + mute + `").getAttribute("aria-pressed") === "` + muted + `"`)
}

func barSite(t *testing.T) *chromeTab {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Sea")
	toneFile(t, filepath.Join(dir, "Harbour.flac"), "flac", "Harbour", "1")
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.jpg"), picture.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)

	b := openChrome(t)
	b.german()
	b.call("Page.enable", nil)
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keepAudio})
	b.visit(server, "/album/Ann/Sea")
	return b
}

// The bar shows cover, title and artist, and its volume is kept in the browser.
func TestPlayerBarInBrowser(t *testing.T) {
	demand(t)
	b := barSite(t)
	b.window(1280, 800)
	b.press("[data-queue]")
	b.wait(barTitle + ` === "Harbour"`)
	b.wait(barArtist + ` === "Cy"`)
	b.wait(barCover)
	b.wait(`document.querySelector("#player [data-now]").getAttribute("href") === "/album/Ann/Sea"`)

	b.heardAt("false", "1", "100")
	b.turn("40")
	b.heardAt("false", "0.4", "40")

	// Muted it keeps the value before, over a reload too.
	b.press(mute)
	b.heardAt("true", "0.4", "0")
	b.call("Page.reload", nil)
	b.wait(`window.heard && document.querySelector("#player [data-title]")?.textContent === "Harbour"`)
	b.heardAt("true", "0.4", "0")
	b.press(mute)
	b.heardAt("false", "0.4", "40")

	// Turned down to nothing is muted; the key and the button bring 40 back.
	b.turn("0")
	b.heardAt("true", "0.4", "0")
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "m", bubbles: true }))`)
	b.heardAt("false", "0.4", "40")
	b.eval(`document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "M", bubbles: true }))`)
	b.heardAt("true", "0.4", "0")

	// Closing the bar forgets what played, not the volume.
	b.turn("70")
	b.press("#player [data-do=close]")
	b.call("Page.reload", nil)
	b.press("[data-queue]")
	b.heardAt("false", "0.7", "70")

	// Step by step down to nothing leaves no level too low to be heard, and one
	// dragged up from muted says so before it is let go.
	b.turn("1")
	b.turn("0")
	b.press(mute)
	b.heardAt("false", "0.1", "10")
	b.press(mute)
	b.eval(volume + `.value = 30; ` + volume + `.dispatchEvent(new Event("input"))`)
	b.heardAt("false", "0.3", "30")
	b.turn("30")

	// A narrow window goes on as loud as it was.
	b.window(600, 800)
	b.wait(volume + `.getBoundingClientRect().width === 0`)
	time.Sleep(settle)
	b.wait(`!heard.muted && Math.abs(heard.volume - 0.3) < 0.001`)
	b.window(1280, 800)

	// A phone sets the loudness itself: what was muted on the wide page is heard,
	// and M changes nothing nobody would hear.
	b.press(mute)
	b.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true})
	b.window(390, 844)
	b.wait(volume + `.getBoundingClientRect().width === 0`)
	b.wait(`document.querySelector("` + mute + `").getBoundingClientRect().width === 0`)
	b.wait(`!heard.muted && heard.volume === 1`)
	b.stroke("m", 77, "m", false)
	b.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": false})
	b.window(1280, 800)
	b.wait(`heard.muted`)

	// What another version may have kept does not stop the player.
	for _, kept := range []string{"x", "5", "{}", `{"level":500,"muted":false}`} {
		b.eval(fmt.Sprintf(`localStorage.setItem("kontor-volume", %q)`, kept))
		b.call("Page.reload", nil)
		b.wait(`window.heard && document.querySelector("[data-queue]")?.offsetWidth > 0`)
		b.heardAt("false", "1", "100")
	}
	b.noErrors()
}
