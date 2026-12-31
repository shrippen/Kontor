package web_test

import "testing"

const (
	manyRow = `document.querySelector('[data-row="bootleg/Many"]')`
	// pageReady says that the scripts of the page run: before, a click loads it anew.
	pageReady = `document.readyState === "complete"`
)

// inBlock says whether a row is shown open in a block, with what it holds.
func inBlock(row, block, has string) string {
	return row + `?.closest("#` + block + `") && ` + row + `.querySelector("details.actions").open && ` + row + `.querySelector('` + has + `')`
}

// A row whose preview was asked for stays open where it is, shows the progress
// there and then the preview with its button, until the page is opened anew
// (Q2-09).
func TestInboxRowStays(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	ask := func(row string) {
		b.wait(row)
		b.eval(row + `.querySelector("details.actions").open = true; ` + row + `.querySelector("[data-preview]").click()`)
	}
	says := func(sentence string) {
		b.wait(`document.querySelector("[data-inbox-part=head] .sub").textContent.includes("` + sentence + `")`)
	}
	const store = `form[action="/eingang/einlagern"]`

	release := hold(t, in)
	b.wait(pageReady)
	b.eval(`window.loadedOnce = true`)
	ask(liveRow)
	b.wait(inBlock(liveRow, "deins", `.pill[data-state=run]`))
	says("Eines ist in Arbeit. Eines braucht dich.")

	// A second one, while the first still waits.
	ask(manyRow)
	b.wait(inBlock(manyRow, "deins", `.pill[data-state=run]`))
	says("2 sind in Arbeit.")
	release()

	says("2 sind bereit.")
	b.wait(inBlock(liveRow, "deins", store))
	b.wait(inBlock(manyRow, "deins", store))
	b.wait(`window.loadedOnce`)

	// Stored, both rows keep their places; the stored one leads to its album,
	// has nothing left to press but the undo, and is not counted.
	const order = `[...document.querySelectorAll("#deins [data-row]")].map((li) => li.dataset.row).join()`
	before := b.eval(order).(string)
	b.eval(liveRow + `.querySelector('` + store + ` button').click()`)
	b.wait(said + `.includes("Eingelagert: Live")`)
	b.wait(liveRow + `?.dataset.doing === "stored" && ` + liveRow + `.closest("#deins")`)
	b.wait(liveRow + `.textContent.includes("eingelagert") && ` + liveRow + `.querySelector('a[href^="/album/"]')`)
	b.wait(liveRow + `.querySelectorAll("button").length === 1 && !` + liveRow + `.querySelector("input:not([type=hidden]), details")`)
	b.wait(inboxCounts + ` === "1,1"`)
	says("Eines ist bereit.")
	b.wait(order + ` === "` + before + `"`)
	b.wait(inBlock(manyRow, "deins", store))
	b.wait(`window.loadedOnce`)
	b.eval(liveRow + `.querySelector("a").click()`)
	b.wait(`location.pathname.startsWith("/album/") && document.querySelector("h1")`)

	// Opened anew, each is where it belongs.
	b.visit(server, "/eingang")
	b.wait(`!window.loadedOnce && ` + manyRow + `?.closest("#bereit")`)
	b.noErrors()
}

// With a box ticked in another row the list is held back, the asked row not.
func TestInboxRowStaysTicked(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")

	b.wait(pageReady)
	const box = manyRow + `.querySelector("input[name=pick]")`
	b.eval(box + `.click(); ` + liveRow + `.querySelector("details.actions").open = true; ` + liveRow + `.querySelector("[data-preview]").click()`)
	b.wait(inBlock(liveRow, "deins", `form[action="/eingang/einlagern"]`))
	b.wait(box + `.checked`)
	b.noErrors()
}
