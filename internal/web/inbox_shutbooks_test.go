package web_test

import (
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The tab of the audiobooks says nothing of the music: only of an audiobook
// library that cannot be read, and nothing of an album.
func TestInboxShutBooksTab(t *testing.T) {
	d := testkit.Database(t)
	novels, albums := repos.NewBooks(d, "novels"), repos.NewAlbums(d)
	keep(t, bookServices, d, books.New([]books.Library{{Name: "novels", Folders: testkit.Folders(t), Books: novels, Marks: repos.NewMark(d).Of("novels"), Paths: bookRules()}}))
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	page := func(music, shelf model.Shut) string {
		t.Helper()
		if err := albums.SetShut(music); err != nil {
			t.Fatal(err)
		}
		if err := novels.SetShut(shelf); err != nil {
			t.Fatal(err)
		}
		_, body := get(t, server, "/eingang?art=hoerbuecher", "de")
		return body
	}

	if body := page(model.Shut{"Bo (alt)"}, nil); strings.Contains(body, "Nicht ganz eingelesen") || strings.Contains(body, "das Album") {
		t.Errorf("says the music:\n%s", body)
	}
	body := page(model.Shut{"Bo (alt)"}, model.Shut{"Ann/Sea"})
	if !strings.Contains(body, "Nicht ganz eingelesen. Ordner, in die Kontor nicht hineinsehen darf: 1.") || !strings.Contains(body, `href="/hoerbuecher/novels/wartung"`) || strings.Contains(body, "das Album") {
		t.Errorf("the audiobooks' own strip:\n%s", body)
	}
}
