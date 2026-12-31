package web_test

import (
	"fmt"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// shelfSpines is what the browser measures of each decade's board: the albums,
// the lines they stand in, the narrowest one, and how many a click at its
// middle does not reach.
const shelfSpines = `[...document.querySelectorAll(".shelf .spines")].reduce(async (before, board) => {
	const done = await before
	// Far boards are not drawn: a click reaches them a frame after the scroll.
	board.scrollIntoView({ block: "start", behavior: "instant" })
	await new Promise((drawn) => requestAnimationFrame(() => requestAnimationFrame(drawn)))
	const all = [...board.children]
	const missed = all.filter((a) => {
		a.scrollIntoView({ block: "center", behavior: "instant" }) // clear of the menu at the foot of a phone
		const r = a.getBoundingClientRect()
		return document.elementFromPoint(r.x + r.width / 2, r.bottom - 3) !== a
	}).length
	return done.concat([[all.length, new Set(all.map((a) => Math.round(a.getBoundingClientRect().bottom))).size,
		Math.floor(Math.min(...all.map((a) => a.getBoundingClientRect().width))), missed].join(" ")])
}, Promise.resolve([])).then((boards) => boards.join(", "))`

// A decade with more albums than one board holds goes on below it: every
// spine stays wide enough to hit, on a desk and on a phone. A small one keeps
// one board.
func TestShelfBoardsInBrowser(t *testing.T) {
	demand(t)
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	add := func(year, count int) {
		for range count {
			one := credit(fmt.Sprintf("Ann/%04d", len(entries)), "Ann", annID, groupID(len(entries)))
			one.Album.Year = year
			entries = append(entries, one)
		}
	}
	add(1975, 7) // shares of a seventh: rounded up they would not fit one board
	add(1985, 600)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	b := signedIn(t, server, "/")

	for width, lines := range map[int]int{1280: 4, 390: 12} {
		b.window(width, 800)
		b.wait(`document.readyState === "complete" && window.innerWidth === ` + fmt.Sprint(width))
		var small, lined, narrow, missed, many int
		got := fmt.Sprint(b.eval(shelfSpines))
		var bigLines, bigNarrow, bigMissed int
		if _, err := fmt.Sscanf(got, "%d %d %d %d, %d %d %d %d", &small, &lined, &narrow, &missed, &many, &bigLines, &bigNarrow, &bigMissed); err != nil {
			t.Fatalf("%d px: %q: %v", width, got, err)
		}
		if small != 7 || lined != 1 || missed != 0 {
			t.Errorf("%d px: small decade: %s", width, got)
		}
		if many != 600 || bigLines < lines || bigNarrow < 5 || bigMissed != 0 {
			t.Errorf("%d px: large decade: %s, want at least %d lines of spines at least 5 px wide", width, got, lines)
		}
		if b.eval(`document.documentElement.scrollWidth > window.innerWidth`) == true {
			t.Errorf("%d px: the page scrolls sideways", width)
		}
	}
	b.noErrors()
}
