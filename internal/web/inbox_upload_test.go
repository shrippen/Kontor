package web_test

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"

	"kontor/internal/db"
)

// uploadSite serves the pages on folders of its own, with asks taken.
func uploadSite(t *testing.T) (*httptest.Server, files.Folders, *repos.Changes) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)
	return server, folders, repos.NewChanges(d)
}

const boundary = "kontorboundary"

// formOf is the form as a browser sends it: fields, then files with their
// paths. A file is "path=content".
func formOf(lane, name string, sent ...string) string {
	var b strings.Builder
	for _, field := range [][2]string{{"lane", lane}, {"name", name}} {
		fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=%q\r\n\r\n%s\r\n", boundary, field[0], field[1])
	}
	for _, file := range sent {
		path, content, _ := strings.Cut(file, "=")
		fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: application/octet-stream\r\n\r\n%s\r\n", boundary, path, content)
	}
	return b.String() + "--" + boundary + "--\r\n"
}

// sendForm posts the body and returns the status and what the page is told.
func sendForm(t *testing.T, server *httptest.Server, body string, header map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/eingang/hochladen", io.NopCloser(bytes.NewBufferString(body)))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	for name, value := range header {
		req.Header.Set(name, value)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, to.Query().Get("hochgeladen")
}

// A folder chosen in the browser lands with its CD folders, without the
// hidden files; single files land in a folder of the name given.
func TestUpload(t *testing.T) {
	server, folders, _ := uploadSite(t)
	inbox := folders[model.RootInbox]

	body := formOf("preview", "", "Fög & Sea/CD1/01.flac=one", "Fög & Sea/CD2/01.flac=two", "Fög & Sea/.DS_Store=x", "Fög & Sea/cover.jpg=pic")
	if code, why := sendForm(t, server, body, nil); code != http.StatusSeeOther || why != "done" {
		t.Fatalf("folder: %d %q", code, why)
	}
	album := filepath.Join(inbox, "preview/Fög & Sea")
	for name, want := range map[string]string{"CD1/01.flac": "one", "CD2/01.flac": "two", "cover.jpg": "pic"} {
		if got, err := os.ReadFile(filepath.Join(album, name)); err != nil || string(got) != want {
			t.Errorf("%s: %q %v, want %q", name, got, err, want)
		}
	}
	if got := testkit.Tree(t, album); len(got) != 6 { // three folders, three files
		t.Errorf("landed %v", got)
	}

	if code, why := sendForm(t, server, formOf("auto", " Rain ", "=", "01.mp3=one", "02.mp3=two"), nil); code != http.StatusSeeOther || why != "done" {
		t.Fatalf("files: %d %q", code, why)
	}
	if got, err := os.ReadFile(filepath.Join(inbox, "auto/Rain/02.mp3")); err != nil || string(got) != "two" {
		t.Errorf("02.mp3: %q %v", got, err)
	}
	if _, page := get(t, server, "/eingang?hochgeladen=done", "de"); !strings.Contains(page, "Hochgeladen.") || !strings.Contains(page, "webkitdirectory") {
		t.Error("the page says nothing of the upload, or lacks its form")
	}
	if _, page := get(t, server, "/eingang", "de"); strings.Count(page, `src="/static/upload.js"`) != 1 {
		t.Error("the page does not load the script of the progress bar once")
	}
}

// A name comes in as it is on the other computer. The browser sends a
// quote as %22 and a backslash as it is. Music whose name starts with a
// dot comes too; what macOS puts beside a file does not.
func TestUploadNames(t *testing.T) {
	server, folders, _ := uploadSite(t)
	body := formOf("preview", "", "7%22 Hits/...One.flac=one", "7%22 Hits/12%22 Mix.flac=two", `7%22 Hits/what\?.flac=three`, "7%22 Hits/._x.flac=no", "7%22 Hits/.hidden/a.txt=no")
	if code, why := sendForm(t, server, body, nil); code != http.StatusSeeOther || why != "done" {
		t.Fatalf("%d %q", code, why)
	}
	album := filepath.Join(folders[model.RootInbox], "preview", `7" Hits`)
	for name, want := range map[string]string{"...One.flac": "one", `12" Mix.flac`: "two", `what\?.flac`: "three"} {
		if got, err := os.ReadFile(filepath.Join(album, name)); err != nil || string(got) != want {
			t.Errorf("%s: %q %v, want %q", name, got, err, want)
		}
	}
	if got := testkit.Tree(t, album); len(got) != 4 { // the folder, three files
		t.Errorf("landed %v", got)
	}
}

// What is refused or breaks off leaves the folders as they were, and the
// page has a text for it.
func TestUploadRefuses(t *testing.T) {
	server, folders, changes := uploadSite(t)
	testkit.Album(t, folders, "auto/There", ".flac", 1)
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "auto/Was/1.flac"}, To: model.Place{Root: model.RootTrash, Rel: "t/1.flac"}}
	if _, err := changes.Add(model.Change{Kind: model.ChangeImport, Title: "A", Folder: "A", State: model.StateUndone, Steps: []model.Step{step}}); err != nil {
		t.Fatal(err)
	}
	before := testkit.Tree(t, filepath.Dir(folders[model.RootInbox]))
	whole := formOf("auto", "", "Fog/01.flac=one", "Fog/02.flac=two")

	for name, c := range map[string]struct{ body, want string }{
		"taken":       {formOf("auto", "", "There/01.flac=one"), "taken"},
		"used":        {formOf("auto", "Was", "01.flac=one"), "used"},
		"lane":        {formOf("library", "", "Fog/01.flac=one"), "nolane"},
		"lane up":     {formOf("..", "", "Fog/01.flac=one"), "nolane"},
		"no name":     {formOf("auto", "", "01.flac=one"), "noname"},
		"no music":    {formOf("auto", "", "Fog/a.txt=one"), "nomusic"},
		"no files":    {formOf("auto", "Fog"), "nomusic"},
		"up":          {formOf("auto", "Fog", "01.flac=one", "../../02.flac=two"), "badname"},
		"up in it":    {formOf("auto", "", "Fog/../../01.flac=one"), "badname"},
		"absolute":    {formOf("auto", "Fog", "01.flac=one", "/etc/02.flac=two"), "badname"},
		"name up":     {formOf("auto", "..", "01.flac=one"), "badname"},
		"name slash":  {formOf("auto", "a/b", "01.flac=one"), "badname"},
		"name hidden": {formOf("auto", ".Fog", "01.flac=one"), "badname"},
		"hidden CD":   {formOf("auto", "", "Fog/01.flac=one", "Fog/...CD2/01.flac=two"), "badname"},
		"own prefix":  {formOf("auto", "", "Fog/01.flac=one", "Fog/.kontor-2.flac=two"), "badname"},
		"long name":   {formOf("auto", strings.Repeat("x", 300), "01.flac=one"), "badname"},
		"broken off":  {whole[:len(whole)-40], "broken"}, // in the head of the second file
		"half a file": {whole[:len(whole)-25], "broken"},
		"one of two":  {whole[:strings.LastIndex(whole, "--"+boundary+"\r")], "broken"},
		"no end":      {strings.TrimSuffix(whole, "--"+boundary+"--\r\n"), "broken"},
		"twice":       {formOf("auto", "", "Fog/01.flac=one", "Fog/01.flac=two"), "broken"},
	} {
		if code, why := sendForm(t, server, c.body, nil); code != http.StatusSeeOther || why != c.want {
			t.Errorf("%s: %d %q, want %q", name, code, why, c.want)
		}
		if after := testkit.Tree(t, filepath.Dir(folders[model.RootInbox])); !maps.Equal(after, before) {
			t.Errorf("%s left something: %v", name, after)
			before = after
		}
		for _, lang := range []string{"de", "en"} {
			if _, page := get(t, server, "/eingang?hochgeladen="+c.want, lang); strings.Contains(page, "inbox.upload.") || !strings.Contains(page, "callout-warn") {
				t.Errorf("%s: no text for %q in %s", name, c.want, lang)
			}
		}
	}

	if code, _ := sendForm(t, server, whole, map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusForbidden {
		t.Errorf("from another site: %d", code)
	}
	if code, why := sendForm(t, server, whole, map[string]string{"Cookie": ""}); why != "" || code == http.StatusOK {
		t.Errorf("not signed in: %d %q", code, why)
	}
	if after := testkit.Tree(t, filepath.Dir(folders[model.RootInbox])); !maps.Equal(after, before) {
		t.Errorf("a request without rights left something: %v", after)
	}
}
