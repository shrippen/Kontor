package web_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// shutting puts a link out of the library in place of the album once its new
// file is there, so that it cannot be read.
type shutting struct {
	*apply.Writer
	dir  string
	done bool
}

func (s *shutting) Do(step model.Step) error {
	s.done = step.To.Root == model.RootLibrary
	return s.Writer.Do(step)
}

func (s *shutting) Sum(place model.Place) (string, error) {
	sum, err := s.Writer.Sum(place)
	if !s.done {
		return sum, err
	}
	s.done = false
	return sum, errors.Join(err, os.Rename(s.dir, s.dir+".away"), os.Symlink(os.TempDir(), s.dir))
}

// Written tags whose album cannot be read after it did work: the page says so.
func TestEditUnread(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann B", "Fog #1")
	testkit.Audio(t, filepath.Join(dir, "1.flac"), model.Tags{"ALBUM": {"Fog"}, "TITLE": {"One"}})
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	writer := &shutting{Writer: apply.New(folders, apply.Writable), dir: dir}
	lib.UseChanges(change.New(repos.NewChanges(d), repos.NewMark(d), writer, folders), queues[in])
	watching(t, in)
	until(t, queues[in].Serving)

	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("t.0.TITLE", "First")
	if code, _ := postLocation(t, server, editPath, form); code != http.StatusSeeOther {
		t.Fatalf("preview: %d", code)
	}
	body = editShows(t, server, "In die Dateien schreiben")
	if code, _ := postLocation(t, server, "/tags-schreiben/Ann%20B/Fog%20%231", editForm(body)); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}

	for lang, want := range map[string]string{
		"de": "Die Änderung ist gemacht. Die Seite stimmt ab dem nächsten Einlesen.",
		"en": "The change is done. The page is right after the next scan.",
	} {
		var page string
		until(t, func() bool {
			_, page = get(t, server, editPath, lang)
			return !strings.Contains(page, "Kontor arbeitet daran.") && !strings.Contains(page, "Kontor is working on it.")
		})
		if !strings.Contains(page, want) || strings.Contains(page, "Hat nicht geklappt") || strings.Contains(page, "Did not work") {
			t.Errorf("%s:\n%s", lang, page)
		}
	}
}
