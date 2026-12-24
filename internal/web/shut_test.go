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

// What could not be read is told on every page of its library until it can be, and
// in full with the advice where the owner looks for what to do. The sign-in page
// names nothing.
func TestShutPages(t *testing.T) {
	d := testkit.Database(t)
	novels, albums := repos.NewBooks(d, "novels"), repos.NewAlbums(d)
	bookServices[d] = books.New([]books.Library{{Name: "novels", Folders: testkit.Folders(t), Books: novels, Marks: repos.NewMark(d).Of("novels"), Paths: bookRules()}})
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	has := func(path, text string, want bool) {
		t.Helper()
		if _, body := get(t, server, path, "de"); strings.Contains(body, text) != want {
			t.Errorf("%s: %q is there: %v", path, text, !want)
		}
	}
	set := func(music, shelf model.Shut) {
		t.Helper()
		if err := albums.SetShut(music); err != nil {
			t.Fatal(err)
		}
		if err := novels.SetShut(shelf); err != nil {
			t.Fatal(err)
		}
	}

	set(model.Shut{"Ann/<Fog>", "lost+found"}, nil)
	has("/", "Nicht ganz eingelesen. Ordner, in die Kontor nicht hineinsehen darf: 1.", true)
	has("/wartung", "<code>Ann/&lt;Fog&gt;</code>", true)
	has("/wartung", "gib Kontor das Recht", true)
	has("/wartung", "lädt nichts herunter", true)
	has("/wartung", "Nichts zu tun", false)
	has("/wartung", "lost+found", false)
	has("/hoerbuecher/novels", "Nicht ganz eingelesen", false)

	set(nil, model.Shut{"Ann/Sea"})
	has("/", "Nicht ganz eingelesen", false)
	has("/wartung", "Nicht ganz eingelesen", false)
	has("/hoerbuecher/novels", "/hoerbuecher/novels/wartung\">", true)
	has("/hoerbuecher/novels", "Nicht ganz eingelesen", true)
	has("/hoerbuecher/novels/wartung", "<code>Ann/Sea</code>", true)
	has("/hoerbuecher/novels/wartung", "lädt nichts herunter", false)
}
