package web_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const editPath = "/tags/Ann%20B/Fog%20%231"

var (
	inputTag  = regexp.MustCompile(`<input[^>]*>`)
	inputName = regexp.MustCompile(` name="([^"]*)"`)
	inputText = regexp.MustCompile(` value="([^"]*)"`)
)

// editForm reads the fields a browser would send back, boxes left alone.
func editForm(body string) url.Values {
	form := url.Values{}
	for _, tag := range inputTag.FindAllString(body, -1) {
		name := inputName.FindStringSubmatch(tag)
		if name == nil || strings.Contains(tag, `type="checkbox"`) {
			continue
		}
		value := ""
		if m := inputText.FindStringSubmatch(tag); m != nil {
			value = m[1]
		}
		form.Add(name[1], value)
	}
	return form
}

// editServer serves an album of two tracks and what add puts in its folder;
// nothing writes before watching.
func editServer(t *testing.T, add ...func(dir string)) (server *httptest.Server, in *inbox.Service, dir string) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	dir = filepath.Join(folders[model.RootLibrary], "Ann B", "Fog #1")
	testkit.Audio(t, filepath.Join(dir, "1.flac"), model.Tags{"ALBUM": {"Fog"}, "TITLE": {"One"}, "GENRE": {"Pop"}, "ISRC": {"X1"}})
	testkit.Audio(t, filepath.Join(dir, "2.flac"), model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Two"}, "GENRE": {"Rock"}, "ISRC": {"X2"}})
	for _, put := range add {
		put(dir)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in = serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	return server, in, dir
}

// The form is there only while changing is on, and holds what the files do.
func TestEditForm(t *testing.T) {
	server, in, _ := editServer(t)
	if _, body := get(t, server, editPath, "de"); !strings.Contains(body, "Ändern ist gerade nicht möglich") || strings.Contains(body, `name="stand"`) {
		t.Errorf("a form while read-only:\n%s", body)
	}
	watching(t, in)
	until(t, queues[in].Serving)

	if _, body := get(t, server, "/album/Ann%20B/Fog%20%231?reiter=tags", "de"); !strings.Contains(body, `href="`+editPath+`"`) {
		t.Errorf("the album has no link to the form:\n%s", body)
	}
	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	for field, want := range map[string]string{"a.ALBUM": "Fog", "a.GENRE": "", "t.1.TITLE": "Two", "t.1.ISRC": "X2"} {
		if form.Get(field) != want {
			t.Errorf("%s is %q, want %q", field, form.Get(field), want)
		}
	}
	if !strings.Contains(body, "je Titel verschieden") {
		t.Errorf("not said that the genres differ:\n%s", body)
	}

	if code, at := postLocation(t, server, editPath, form); code != http.StatusSeeOther || at != editPath+"?gleich" {
		t.Errorf("an untouched form: %d to %s", code, at)
	}
	form.Set("stand", "old")
	if code, _ := postLocation(t, server, editPath, form); code != http.StatusConflict {
		t.Errorf("an old form: %d, want 409", code)
	}
	if code, _ := get(t, server, "/tags/No/Album", "de"); code != http.StatusNotFound {
		t.Errorf("no album: %d, want 404", code)
	}
}

// The preview and the writing, as a browser goes through them.
func TestEditWritten(t *testing.T) {
	server, in, dir := editServer(t)
	watching(t, in)
	until(t, queues[in].Serving)

	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("t.1.TITLE", "Second")
	form.Set("neu.name", "mood")
	form.Set("neu.wert", "calm")
	if code, at := postLocation(t, server, editPath, form); code != http.StatusSeeOther || at != editPath {
		t.Fatalf("preview: %d to %s", code, at)
	}
	body = editShows(t, server, "In die Dateien schreiben")
	for _, want := range []string{`<td class="was" data-label="Vorher">Two</td><td class="now" data-label="Nachher">Second</td>`, "Bei allen 2 Titeln gleich", "<code>MOOD</code>", `data-label="Nachher">calm</td>`, "Papierkorb (2 Dateien)"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "trash:") || strings.Contains(body, "Papierkorb/") {
		t.Errorf("the way over the trash shows:\n%s", body)
	}
	if strings.Contains(body, "GENRE") || strings.Contains(body, "ISRC") {
		t.Errorf("a field nobody touched changes:\n%s", body)
	}

	if code, _ := postLocation(t, server, "/tags-schreiben/Ann%20B/Fog%20%231", editForm(body)); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}
	editShows(t, server, `value="Second"`)
	if tags, err := taglib.ReadTags(filepath.Join(dir, "2.flac")); err != nil || !slices.Equal(tags["TITLE"], []string{"Second"}) || !slices.Equal(tags["GENRE"], []string{"Rock"}) {
		t.Errorf("file: %v %v", tags, err)
	}
	if _, body := get(t, server, "/verlauf", "de"); !strings.Contains(body, "Tags von Fog geändert") {
		t.Errorf("not in the history:\n%s", body)
	}
}

// editShows polls the page until it holds want, and returns it.
func editShows(t *testing.T, server *httptest.Server, want string) string {
	t.Helper()
	body := ""
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, editPath, "de"); strings.Contains(body, want) {
			return body
		}
	}
	t.Fatalf("no %q:\n%s", want, body)
	return ""
}

// The page says which file and tag stand in the way, in place of a preview.
func TestEditUnfit(t *testing.T) {
	const written, named = "ITUNNORM", "iTunNORM"
	server, in, _ := editServer(t, func(dir string) {
		path := filepath.Join(dir, "3.m4b")
		testkit.Audio(t, path, model.Tags{"ALBUM": {"Fog"}, "TITLE": {"Three"}, written: {"1"}})
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, bytes.Replace(data, []byte(written), []byte(named), 1), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	watching(t, in)
	until(t, queues[in].Serving)

	_, body := get(t, server, editPath, "de")
	form := editForm(body)
	form.Set("a.LABEL", "New")
	if code, _ := postLocation(t, server, editPath, form); code != http.StatusSeeOther {
		t.Fatalf("preview: %d", code)
	}
	body = editShows(t, server, "3.m4b: Beim Schreiben ginge der Tag „"+named+"“ verloren")
	if strings.Contains(body, "In die Dateien schreiben") {
		t.Errorf("writing is offered:\n%s", body)
	}
}
