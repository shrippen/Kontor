package web_test

import (
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

const calm = "Nichts davon eilt"

// A book that holds the inbox is not told as nothing urgent, also on the page
// of the music, which leads to it.
func TestCalmBooksHold(t *testing.T) {
	const shelf = "Novels & Plays"
	care := "/hoerbuecher/" + url.PathEscape(shelf) + "/wartung"
	a := arrivalsBy(t, "$title/$title")
	a.serve(t)
	testkit.Audio(t, filepath.Join(a.novels[model.RootLibrary], "Rain/Rain.m4b"), model.Tags{"ALBUM": {"Rain"}, "ASIN": {"a number"}})
	if _, err := a.books.Scan(t.Context(), shelf, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/wartung", care} {
		body := html.UnescapeString(a.page(t, path, "Wartung"))
		if strings.Contains(body, calm) || !strings.Contains(body, care+`#grund">`) {
			t.Errorf("%s: calm, or no link to what holds up\n%s", path, body)
		}
	}
	if body := a.page(t, care, "Wartung"); !strings.Contains(body, `<section id="grund">`) {
		t.Error("the link leads nowhere")
	}
}

// A folder of the music nobody may look into holds up on the pages of the
// audiobooks too.
func TestCalmMusicShut(t *testing.T) {
	s, server := newSides(t)
	testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	musicRead(s)

	said := func(want bool) {
		t.Helper()
		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) != want || strings.Contains(body, `href="/wartung#grund">Musik`) == want {
				t.Errorf("%s: calm should be %v\n%s", path, want, body)
			}
		}
	}
	said(true)
	if err := s.albums.SetShut(model.Shut{"Ann/Sea"}); err != nil {
		t.Fatal(err)
	}
	said(false)
}

// A library that could not be read is not told as nothing urgent: the page it
// leads to says what failed.
func TestCalmScanFailed(t *testing.T) {
	for _, c := range []struct {
		name, at, says string // says: in the section the link leads to
		fail           func(sides)
	}{
		{"music", "/wartung", "noch nicht ganz eingelesen", func(s sides) { s.read(errGone) }},
		{"books", carePage, "Kontor lagert nichts von selbst ein: wartet auf Einlesen", func(s sides) { s.readBooks(errGone) }},
	} {
		s, server := newSides(t)
		testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
		musicRead(s)
		c.fail(s)

		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) || !strings.Contains(body, c.at+`#grund">`) {
				t.Errorf("%s, %s: calm, or no link to what holds up\n%s", c.name, path, body)
			}
		}
		_, body := get(t, server, c.at, "de")
		_, reasons, _ := strings.Cut(body, `<section id="grund">`)
		reasons, _, _ = strings.Cut(reasons, "</section>")
		if !strings.Contains(html.UnescapeString(reasons), c.says) || !strings.Contains(body, "Einlesen gescheitert: gone") {
			t.Errorf("%s: the link leads to no reason\n%s", c.name, body)
		}
	}
}

// That the music is not read whole stands in the open, once, however many
// albums are folded away below it.
func TestPartlyReadOpen(t *testing.T) {
	const want = `<p class="callout callout-warn" role="status">Die Musik ist noch nicht ganz eingelesen. Befunde können fehlen.</p>`
	for _, albums := range []int{1, 6} {
		s, server := newSides(t)
		for i := range albums {
			s.file(s.music, fmt.Sprintf("Ann/%d/1.flac", i), "broken")
		}
		musicRead(s)
		s.read(errGone)

		_, body := get(t, server, "/wartung", "de")
		if strings.Count(body, want) != 1 || strings.Count(body, "Die Musik ist noch nicht ganz eingelesen.") != 1 {
			t.Errorf("%d albums: not said once in the open\n%s", albums, body)
		}
	}
}

// A card of the advice names folders and files, which wrap however long their
// words are: the page stays as wide as a phone.
func TestAdviceCardsWrap(t *testing.T) {
	_, server := newSides(t)
	if _, css := get(t, server, "/static/kontor.css", "de"); !strings.Contains(css, ".detail-card>small{overflow-wrap:anywhere}") {
		t.Error("a long name makes the page wider than the phone")
	}
}

// So does why the last scan failed, below the bar on every page.
func TestScanStripWraps(t *testing.T) {
	_, server := newSides(t)
	_, css := get(t, server, "/static/kontor.css", "de")
	_, strip, _ := strings.Cut(css, ".scan-strip{")
	if rule, _, _ := strings.Cut(strip, "}"); !strings.Contains(rule, "overflow-wrap:anywhere") {
		t.Errorf("a long name makes the page wider than the phone: %q", rule)
	}
}

// A lane of the inbox nobody may look into is no calm either, with nothing waiting: the
// link leads to its name.
func TestCalmLaneShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s, server := newSides(t)
		testkit.Audio(t, filepath.Join(s.shelf[model.RootLibrary], "Ann/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
		musicRead(s)
		lane := filepath.Join(s.music[model.RootInbox], model.LaneAuto)
		if err := os.MkdirAll(lane, 0o755); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, lane)
		if err := inboxes[server].Pass(t.Context(), time.Now(), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/wartung", carePage} {
			_, body := get(t, server, path, "de")
			if strings.Contains(body, calm) || !strings.Contains(body, `href="/wartung#grund">Musik`) {
				t.Errorf("%s: calm, or no link to what holds up\n%s", path, body)
			}
		}
		_, body := get(t, server, "/wartung", "de")
		_, reasons, _ := strings.Cut(body, `<section id="grund">`)
		if !strings.Contains(reasons, "Kontor darf in auto nicht hineinsehen") {
			t.Errorf("the link leads to no reason\n%s", body)
		}
	})
}
