package web_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const (
	movesPage = fixPage + "?art=book.folder"
	textsPage = fixPage + "?art=book.desc"
	waitCard  = `<article class="hint-card is-row"`
)

// manyBooks has 250 books that can move and 210 that wait, as two want one folder each.
func manyBooks(t *testing.T) (server *httptest.Server, service *books.Service, begin func()) {
	t.Helper()
	server, service, begin, root := fixing(t, nil)
	for i := range 460 {
		title := fmt.Sprintf("Book %03d", i)
		if i >= 250 {
			title = fmt.Sprintf("Twice %03d", i/2)
		}
		testkit.Audio(t, filepath.Join(root, "Ann", fmt.Sprintf("old %03d", i), "a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	folderList(t, server)
	return server, service, begin
}

// olds are the folders "Ann/old <from>" up to before to.
func olds(from, to int) (out []string) {
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf("Ann/old %03d", i))
	}
	return out
}

// A page lists 200 books of each list, tells how many there are, and leads to the others.
func TestCarePages(t *testing.T) {
	server, _, _ := manyBooks(t)
	const next, before = `href="?art=book.folder&seite=1#liste">Weiter<`, `href="?art=book.folder&seite=0#liste">Zurück<`
	for _, c := range []struct {
		query    string
		from, to int // the books to move
		waiting  int
		want     []string
	}{
		{"", 0, 200, 200, []string{"1–200 von 250", "Alle auf dieser Seite auswählen", next, "Seite 1 von 2", `href="?art=book.folder&wartet=1#wartet">Weiter<`}},
		{"&seite=1", 200, 250, 200, []string{"201–250 von 250", before, "&seite=1&neu=1#liste", "&seite=1&haken=keine&neu=1#liste", `/verschieben?seite=1"`}},
		{"&seite=1&wartet=1", 200, 250, 10, []string{"Seite 2 von 2", `href="?art=book.folder&seite=1&wartet=0#wartet">Zurück<`, `href="?art=book.folder&seite=0&wartet=1#liste">Zurück<`}},
		{"&seite=99", 200, 250, 200, nil},
		{"&seite=-1", 0, 200, 200, nil},
		{"&buch=Ann/old+249", 200, 250, 200, nil}, // a link of the book's page
		{"&buch=Ann/old+459", 0, 200, 10, []string{`href="?art=book.folder&seite=1&wartet=1#liste">Weiter<`}},
		{"&buch=gone&grund=voll", 0, 200, 200, []string{next}},
	} {
		body := html.UnescapeString(says(t, server, movesPage+c.query, "250 Bücher können umziehen", "210 Bücher warten auf dich"))
		if got := folders(picked(body)); !slices.Equal(got, olds(c.from, c.to)) {
			t.Errorf("%q: %d books to move, %q", c.query, len(got), got)
		}
		if got := strings.Count(body, waitCard); got != c.waiting {
			t.Errorf("%q: %d books wait, want %d", c.query, got, c.waiting)
		}
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%q: no %q", c.query, want)
			}
		}
	}

	const none = "&haken=keine&seite=1"
	if body := html.UnescapeString(says(t, server, movesPage+none)); len(picked(body)) != 0 || !strings.Contains(body, `href="?art=book.folder&haken=keine&seite=0#liste">Zurück<`) {
		t.Error("the page beside has the ticks again")
	}
	if _, english := get(t, server, movesPage, "en"); !strings.Contains(english, "1–200 of 250") || !strings.Contains(english, "Page 1 of 2") {
		t.Error("not in English")
	}
	says(t, server, "/static/kontor.css", "#wartet{scroll-margin-top") // else the bar covers it
	says(t, server, "/hoerbuecher/Novels%20&%20Plays/buch/Ann/old%20249", "?art=book.folder&amp;buch=Ann%2fold%20249#liste")
}

// The link of a book that waits leads on to the list it is in; to turn the pages of one
// list leaves the other where it is.
func TestCarePagesBook(t *testing.T) {
	server, _, _ := manyBooks(t)
	for book, want := range map[string]string{"249": "", "250": movesPage + "#wartet", "459": movesPage + "&wartet=1#wartet", "gone": ""} {
		if got := leads(t, server, movesPage+"&buch=Ann/old+"+book); got != want {
			t.Errorf("%s: on to %q, want %q", book, got, want)
		}
	}
	body := html.UnescapeString(says(t, server, movesPage+"&buch=Ann/old+249"))
	if want := `href="?art=book.folder&seite=1&wartet=1#wartet">Weiter<`; !strings.Contains(body, want) {
		t.Errorf("the books to move turn back: no %q", want)
	}
}

// While Kontor looks around the books, the way back to the list keeps book and pages.
func TestCarePagesLook(t *testing.T) {
	server, service, _ := manyBooks(t)
	done := make(chan struct{})
	wait := func(ctx context.Context) error {
		select {
		case <-done:
		case <-ctx.Done():
		}
		return nil
	}
	if err := lookQueues[service].Add(jobs.Job{Kind: "test", Run: wait}); err != nil {
		t.Fatal(err)
	}
	if err := careOf(t, service).Look("Novels & Plays"); err != nil {
		t.Fatal(err)
	}
	reload := regexp.MustCompile(`href="([^"]*)" data-scan-reload`)
	ways := map[string]string{} // by query
	for query, want := range map[string]string{
		"":                               "",
		"&buch=Ann/old+249":              "&buch=Ann%2Fold+249",
		"&buch=Ann/old+459":              "&buch=Ann%2Fold+459",
		"&seite=1&wartet=1&grund=voll":   "&seite=1&wartet=1",
		"&buch=Ann/old+249&haken=x&ab=9": "&buch=Ann%2Fold+249",
	} {
		found := reload.FindStringSubmatch(html.UnescapeString(says(t, server, movesPage+query)))
		if found == nil || found[1] != movesPage+want {
			t.Errorf("%q: back by %q", query, found)
			continue
		}
		ways[query] = found[1]
	}
	if body := html.UnescapeString(says(t, server, movesPage+"&buch=Ann/old+249")); !strings.Contains(body, `href="?art=book.folder&buch=Ann%2Fold+249&wartet=1#wartet">Weiter<`) {
		t.Error("the pages of those that wait forget the book")
	}

	close(done)
	idle(t, service)
	for query, book := range map[string]string{"&buch=Ann/old+249": "249", "&buch=Ann/old+459": "459", "&seite=1&wartet=1&grund=voll": "459"} {
		if body := says(t, server, ways[query]); !strings.Contains(body, "/buch/Ann/old%20"+book+`"`) {
			t.Errorf("%q: led to no %s", query, book)
		}
	}
}

// The button takes what is ticked on its page, no book more, and every way back leads to
// that page.
func TestCarePagesRun(t *testing.T) {
	server, service, begin := manyBooks(t)
	const page, action = movesPage + "&seite=1", fixPage + "/verschieben?seite=1"
	body := says(t, server, page)

	if status, to := postLocation(t, server, action, url.Values{}); status != http.StatusSeeOther || to != movesPage+"&grund=keins&haken=keine&seite=1" {
		t.Error("nothing ticked:", status, to)
	}
	_, ask := postBody(t, server, action, url.Values{"buch": picked(body)["buch"]})
	if ask = html.UnescapeString(ask); strings.Count(ask, `name="buch"`) != 50 || !strings.Contains(ask, `/verschieben?seite=1"`) || !strings.Contains(ask, movesPage[len(fixPage):]+"&haken=keine&seite=1#liste") {
		t.Errorf("the question:\n%s", ask)
	}

	if status, to := postLocation(t, server, action, picked(body)); status != http.StatusSeeOther || to != movesPage {
		t.Error("taken:", status, to)
	}
	begin()
	careOf(t, service).AwaitFix(t.Context(), "Novels & Plays")
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	left := folderList(t, server, "50 von 50", "200 Bücher können umziehen", "Alle auswählen")
	if got := folders(picked(left)); !slices.Equal(got, olds(0, 200)) || strings.Contains(left, "von 200") {
		t.Errorf("%d are left: %q", len(got), got)
	}
}

// So are the texts cut.
func TestCarePagesTexts(t *testing.T) {
	texts := map[string]string{}
	for _, folder := range olds(0, 201) {
		texts[folder] = "K\xe4se"
	}
	server, _, _, _ := fixing(t, texts)
	first := says(t, server, textsPage, "1–200 von 201")
	last := says(t, server, textsPage+"&seite=1", "201–201 von 201", `/texte?seite=1"`)
	if got := append(folders(picked(first)), folders(picked(last))...); !slices.Equal(got, olds(0, 201)) || len(folders(picked(last))) != 1 {
		t.Errorf("%d: %q", len(got), got)
	}
}

// Files beside many books are cut with the books that wait.
func TestCarePagesBeside(t *testing.T) {
	server, service, _, root := fixing(t, nil)
	for i := range 201 {
		o := tidy{t, root, t.TempDir()}
		o.file(fmt.Sprintf("Ann %03d/x/Audio/1.m4b", i), fmt.Sprintf("Fog %d|Ann", i))
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("Ann %03d/x/some.pdf", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"": 200, "&wartet=1": 1} {
		folderList(t, server)
		if got := strings.Count(says(t, server, movesPage+query, "201 Bücher warten auf dich"), "/some.pdf</code>"); got != want {
			t.Errorf("%q: %d, want %d", query, got, want)
		}
	}
}
