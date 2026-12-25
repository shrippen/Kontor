package web_test

import (
	"fmt"
	"html"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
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
