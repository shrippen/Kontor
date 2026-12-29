package web_test

import (
	"context"
	"database/sql"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const novelsName = "Novels & Plays"

// bookInboxes are the folders of the books of a test, which the inbox leaves
// alone, as cmd/kontor has it. A library without one has none to leave.
func bookInboxes(d *sql.DB) (out []string) {
	novels := bookServices[d]
	if novels == nil {
		return nil
	}
	for _, name := range novels.Names() {
		if novels.Library(name).Inbox != "" {
			out = append(out, novels.InboxFolder(name, model.LaneAuto), novels.InboxFolder(name, model.LanePreview))
		}
	}
	return out
}

// bookForm is formOf for a book of the library.
func bookForm(novels, lane, name string, sent ...string) string {
	field := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"library\"\r\n\r\n" + novels + "\r\n"
	return field + formOf(lane, name, sent...)
}

// bookSite is the books of newArrivals with an inbox that takes uploads.
func bookSite(t *testing.T) (arrivals, *httptest.Server) {
	t.Helper()
	a := newArrivals(t)
	server, in := serveInbox(t, a.db, library.New(repos.NewAlbums(a.db), repos.NewMark(a.db), a.music, rules(t)), a.music, nil)
	watching(t, in)
	a.server = server
	return a, server
}

// A book lands in the folder of its library, in preview or auto, as a folder,
// single files or a ZIP, and shows in the list once it was read (#373).
func TestUploadBook(t *testing.T) {
	a, server := bookSite(t)
	for _, c := range []struct {
		body, folder string
		want         []string
	}{
		{bookForm(novelsName, "preview", "", "Rain/CD1/01.mp3=one", "Rain/desc.txt=two", "Rain/reader.txt=bob", "Rain/cover.jpg=pic", "Rain/.DS_Store=x"),
			"preview/Audiobooks/Rain", []string{"CD1/01.mp3", "desc.txt", "reader.txt", "cover.jpg"}},
		{bookForm(novelsName, "auto", "Tide", "a.m4b=one", "b.m4a=two"), "auto/Audiobooks/Tide", []string{"a.m4b", "b.m4a"}},
		{bookForm(novelsName, "preview", "", "Gull.zip="+zipOf(t, "Gull/01.mp3=one", "Gull/desc.txt=two")), "preview/Audiobooks/Gull", []string{"01.mp3", "desc.txt"}},
	} {
		if code, why := sendForm(t, server, c.body, nil); code != http.StatusSeeOther || why != "done" {
			t.Fatalf("%s: %d %q", c.folder, code, why)
		}
		dir := filepath.Join(a.inbox, c.folder)
		for _, name := range c.want {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(data) != 3 {
				t.Errorf("%s/%s: %q %v", c.folder, name, data, err)
			}
		}
		files := 0
		for path := range testkit.Tree(t, dir) {
			if filepath.Ext(path) != "" {
				files++
			}
		}
		if files != len(c.want) {
			t.Errorf("%s: %d files, want %v", c.folder, files, c.want)
		}
	}

	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a.page(t, "/eingang?art=hoerbuecher&hochgeladen=done&fach=book", "Das Buch erscheint in der Liste", "Rain", "Tide", "Gull")
}

// The page leads back to the tab of the books.
func TestUploadBookAnswer(t *testing.T) {
	_, server := bookSite(t)
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/eingang/hochladen", strings.NewReader(bookForm(novelsName, "preview", "Rain", "01.mp3=one")))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if to := res.Header.Get("Location"); to != "/eingang?art=hoerbuecher&fach=book&hochgeladen=done" {
		t.Errorf("to %q", to)
	}
}

// What is refused for a book leaves all folders as they were.
func TestUploadBookRefuses(t *testing.T) {
	a, server := bookSite(t)
	testkit.Album(t, a.music, "preview/Audiobooks/There", ".mp3", 1)
	step := model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: "auto/Audiobooks/Was/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "t/1.mp3"}}
	if _, err := repos.NewChanges(a.db).Of(novelsName).Add(model.Change{Kind: model.ChangeImport, Title: "A", Folder: "auto/Audiobooks/Was", State: model.StateUndone, Steps: []model.Step{step}}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(a.inbox)
	before := testkit.Tree(t, root)
	whole := bookForm(novelsName, "preview", "", "Fog/01.mp3=one", "Fog/02.mp3=two")

	for name, c := range map[string]struct{ body, want string }{
		"taken":      {bookForm(novelsName, "preview", "", "There/01.mp3=one"), "taken"},
		"used":       {bookForm(novelsName, "auto", "Was", "01.mp3=one"), "used"},
		"unknown":    {bookForm("Nothing", "preview", "", "Fog/01.mp3=one"), "nolane"},
		"prepare":    {bookForm(novelsName, "prepare", "", "Fog/01.mp3=one"), "nolane"},
		"bootleg":    {bookForm(novelsName, "bootleg", "", "Fog/01.mp3=one"), "nolane"},
		"lane up":    {bookForm(novelsName, "..", "", "Fog/01.mp3=one"), "nolane"},
		"no audio":   {bookForm(novelsName, "preview", "", "Fog/desc.txt=one"), "nomusic"},
		"no name":    {bookForm(novelsName, "preview", "", "01.mp3=one"), "noname"},
		"up":         {bookForm(novelsName, "preview", "Fog", "01.mp3=one", "../../02.mp3=two"), "badname"},
		"absolute":   {bookForm(novelsName, "preview", "Fog", "01.mp3=one", "/etc/02.mp3=two"), "badname"},
		"name up":    {bookForm(novelsName, "preview", "..", "01.mp3=one"), "badname"},
		"name slash": {bookForm(novelsName, "preview", "a/b", "01.mp3=one"), "badname"},
		"hidden CD":  {bookForm(novelsName, "preview", "", "Fog/01.mp3=one", "Fog/.CD2/01.mp3=two"), "badname"},
		"ZIP up":     {bookForm(novelsName, "preview", "", "Fog.zip="+zipOf(t, "01.mp3=one", "../02.mp3=two")), "badname"},
		"broken off": {whole[:len(whole)-25], "broken"},
		"no end":     {strings.TrimSuffix(whole, "--"+boundary+"--\r\n"), "broken"},
	} {
		if code, why := sendForm(t, server, c.body, nil); code != http.StatusSeeOther || why != c.want {
			t.Errorf("%s: %d %q, want %q", name, code, why, c.want)
		}
		if after := testkit.Tree(t, root); !maps.Equal(after, before) {
			t.Errorf("%s left something: %v", name, after)
		}
	}
}

// While read-only no book comes in.
func TestUploadBookReadOnly(t *testing.T) {
	a := newArrivals(t)
	before := testkit.Tree(t, filepath.Dir(a.inbox))
	if code, why := sendForm(t, a.server, bookForm(novelsName, "preview", "Fog", "01.mp3=one"), nil); code != http.StatusSeeOther || why != "readonly" {
		t.Errorf("%d %q", code, why)
	}
	if after := testkit.Tree(t, filepath.Dir(a.inbox)); !maps.Equal(after, before) {
		t.Errorf("something came: %v", after)
	}
}

// The choice of music or book shows only where there is a library of
// audiobooks; on their tab a book is chosen.
func TestUploadChoice(t *testing.T) {
	_, server := bookSite(t)
	_, all := get(t, server, "/eingang", "de")
	_, books := get(t, server, "/eingang?art=hoerbuecher", "de")
	option := `<option value="Novels &amp; Plays">Hörbuch</option>`
	if !strings.Contains(all, option) || !strings.Contains(books, `<option value="Novels &amp; Plays" selected>Hörbuch</option>`) {
		t.Error("no choice, or no book chosen on its tab")
	}
	music, _, _ := uploadSite(t)
	if _, page := get(t, music, "/eingang?art=hoerbuecher", "de"); strings.Contains(page, `name="library"`) {
		t.Error("a choice without a library of audiobooks")
	}
}

// keptLanes are all the browser keeps of the lanes.
const keptLanes = `JSON.stringify(localStorage)`

// The kind chosen decides which lanes there are and which sentence shows. The
// browser keeps the lane of the music, none of the books.
func TestUploadChoiceInBrowser(t *testing.T) {
	demand(t)
	_, server := bookSite(t)
	b := signedIn(t, server, "/eingang")
	const (
		kind  = `document.querySelector("[data-upload-kind]")`
		lane  = `document.querySelector("[data-lane]")`
		hint  = `[...document.querySelectorAll("[data-lane-hint]")].filter((p) => !p.hidden).map((p) => p.dataset.laneHint).join()`
		lanes = `[...document.querySelector("[data-lane]").options].filter((o) => !o.disabled).map((o) => o.value).join()`
	)
	pick := func(what, value string) {
		b.eval(`(() => { const s = ` + what + `; s.value = ` + value + `; s.dispatchEvent(new Event("change")) })()`)
	}
	b.wait(`document.readyState === "complete" && ` + kind)
	b.eval(`localStorage.clear()`)
	pick(lane, `"bootleg"`)
	pick(kind, kind+`.options[1].value`)
	b.wait(lanes + ` === "preview,auto"`)
	b.wait(lane + `.value === "preview"`)
	b.wait(hint + ` === "book-preview"`)
	pick(lane, `"auto"`)
	b.wait(hint + ` === "book-auto"`)
	pick(lane, `"preview"`)
	if kept := b.eval(keptLanes); kept != `{"kontor-upload-lane":"bootleg"}` {
		t.Errorf("kept %v", kept)
	}
	pick(kind, `""`)
	b.wait(lane + `.value === "bootleg"`)
	b.wait(lanes + ` === "preview,auto,prepare,bootleg"`)
	b.wait(hint + ` === "bootleg"`)

	b.visit(server, "/eingang?art=hoerbuecher")
	b.wait(`location.search.includes("art=") && document.readyState === "complete"`)
	b.wait(kind + `.selectedIndex === 1`)
	b.wait(lane + `.value === "preview"`)
	b.wait(hint + ` === "book-preview"`)
	b.noErrors()
}

// The chosen lane shows in full, not cut off by its column.
func TestUploadLaneFitsInBrowser(t *testing.T) {
	demand(t)
	_, server := bookSite(t)
	b := signedIn(t, server, "/eingang")
	// The select beside a copy of it that is as wide as its words ask.
	const short = `(() => { const s = document.querySelector("[data-lane]"); const c = s.cloneNode(true);
		c.value = s.value; c.style.cssText = "width:auto;position:absolute"; s.after(c);
		const by = c.offsetWidth - s.offsetWidth; c.remove(); return by })()`
	for _, width := range []int{1280, 390} {
		b.window(width, 900)
		b.wait(`document.readyState === "complete" && document.querySelector("[data-lane]")`)
		b.eval(`document.querySelector("form[data-upload]").closest("details").open = true; document.fonts.ready`)
		if by := b.eval(short); by.(float64) > 0 {
			t.Errorf("%d px: the lane is %v px short", width, by)
		}
	}
}
