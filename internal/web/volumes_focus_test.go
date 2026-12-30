package web_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A renewal gives the focus back to the fold that had it, not to the one above
// it in the same series.
func TestVolumesFocusInBrowser(t *testing.T) {
	demand(t)
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Novels": testkit.Folders(t)})
	if err := repos.NewBooks(d, "Novels").Put(model.BookEntry{Folder: "Ann/One", Format: "m4b", Audio: 1,
		Book: model.Book{Title: "One", ASIN: "A000000001", Series: []model.BookSeries{{Name: "Water", Part: "1"}}}}); err != nil {
		t.Fatal(err)
	}
	edition := func(n int, part string) model.ShopVolume {
		return model.ShopVolume{ASIN: fmt.Sprintf("A%09d", n), Title: "Sea " + part, Part: part, Language: "german", Date: "2020-01-01", URL: "https://www.audible.de/pd/" + part}
	}
	found := []model.ShopVolume{edition(20, "1-3")}
	for n := 1; n <= 9; n++ {
		found = append(found, edition(n, fmt.Sprint(n)))
	}
	audibleOf[d] = found
	t.Cleanup(func() { delete(audibleOf, d) })
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	_, form := visit(t, server)
	const list = "/hoerbuecher/Novels?ansicht=reihe"
	form("/hoerbuecher/Novels/reihen", url.Values{"reihe": {"Water"}}, 303)
	await(t, server, list, "Sammelbände und ohne Nummer")

	b := signedIn(t, server, list)
	const apart = `[...document.querySelectorAll("#view .volumes summary")].find((s) => s.textContent.trim() === "Sammelbände und ohne Nummer")`
	b.wait(apart + ` && window.kontorShow && document.readyState === "complete"`)
	b.eval(`(async () => {
		for (const src of ["/static/live.js", "/static/focus.js", "/static/replacepage.js"]) {
			await new Promise((done) => { const s = document.createElement("script"); s.src = src; s.onload = done; document.body.append(s); });
		}
		` + apart + `.focus();
		await window.kontorPage.replacePage(await (await fetch(location.href)).text(), new URL(location.href));
	})()`)
	time.Sleep(time.Second) // the scripts of the new page are in
	b.wait(`document.activeElement === ` + apart)
	b.noErrors()
}
