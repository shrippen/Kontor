package web_test

import (
	"bytes"
	"html"
	"mime/multipart"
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

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

const (
	editShelf = "/hoerbuecher/Novels%20&%20Plays"
	editFog   = editShelf + "/bearbeiten/Ann/Fog"
	writeFog  = editShelf + "/schreiben/Ann/Fog"
)

// bookFormOf are the fields of the edit page as a browser would send them.
func bookFormOf(body string) url.Values {
	out := url.Values{}
	for _, m := range regexp.MustCompile(`name="(gesehen|titel|untertitel|autoren|sprecher|reihe|teil|jahr|verlag|sprache|asin)"[^>]*? value="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		out.Set(m[1], html.UnescapeString(m[2]))
	}
	about := regexp.MustCompile(`(?s)name="beschreibung"[^>]*>\n(.*?)</textarea>`).FindStringSubmatch(body)
	if about != nil {
		out.Set("beschreibung", html.UnescapeString(about[1]))
	}
	return out
}

// sendBookEdit posts the form as the page does, with a picture if there is one, and
// returns the status and where it leads.
func sendBookEdit(t *testing.T, server string, cookie string, form url.Values, picture []byte) (int, string) {
	t.Helper()
	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	for name := range form {
		parts.WriteField(name, form.Get(name))
	}
	if picture != nil {
		file, err := parts.CreateFormFile("datei", "new.jpg")
		if err != nil {
			t.Fatal(err)
		}
		file.Write(picture)
	}
	parts.Close()
	req, _ := http.NewRequest(http.MethodPost, server+editFog, &body)
	req.Header.Set("Content-Type", parts.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: cookie})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}

// awaitEdit reloads the edit page until it shows all of these.
func awaitEdit(t *testing.T, server *httptest.Server, want ...string) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		status, body := get(t, server, editFog, "de")
		missing := slices.ContainsFunc(want, func(text string) bool { return !strings.Contains(body, text) })
		if status == http.StatusOK && !missing && !strings.Contains(body, "data-await") {
			return body
		}
		if time.Now().After(end) {
			t.Fatalf("no %q: %d %s", want, status, body)
		}
	}
}

// From the page of a book to the written change: form, preview, write.
func TestBookEditPage(t *testing.T) {
	server, _, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	begin()
	says(t, server, editShelf+"/buch/Ann/Fog", `/bearbeiten/Ann/Fog"`, "Bearbeiten")

	form := bookFormOf(says(t, server, editFog, "Hörbuch bearbeiten", `value="Fog"`, "Old."))
	form.Set("titel", "Mist")
	form.Set("jahr", "2001")
	status, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	if status != http.StatusSeeOther || to != editFog {
		t.Fatal(status, to)
	}
	body := awaitEdit(t, server, `id="vorschau"`)
	if !strings.Contains(body, `value="Mist"`) || !strings.Contains(body, "Mist") {
		t.Error("the typed title is gone")
	}

	change := regexp.MustCompile(`name="change" value="(\d+)"`).FindStringSubmatch(body)
	if status, to := postLocation(t, server, writeFog, url.Values{"change": {change[1]}}); status != http.StatusSeeOther || to != editFog {
		t.Fatal(status, to)
	}
	// The folder is named after the old title.
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, body := get(t, server, editFog, "de"); strings.Contains(body, "/verlauf/"+change[1]) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not written")
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Ann/Fog/a.m4b")); err != nil {
		t.Error(err)
	}
}

// What cannot be done is said on the page.
func TestBookEditPageRefused(t *testing.T) {
	server, _, begin, _ := fixing(t, map[string]string{"Ann/Fog": "Old."})
	begin()
	form := bookFormOf(says(t, server, editFog))

	if status, _ := sendBookEdit(t, server.URL, tokens[server], url.Values{"titel": {"x"}}, nil); status != http.StatusBadRequest {
		t.Error("a form without fields:", status)
	}
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, "Es gibt nichts zu schreiben")
	sendBookEdit(t, server.URL, tokens[server], form, []byte("no picture"))
	awaitEdit(t, server, "Das ist kein JPEG")
	form.Set("gesehen", "old")
	_, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	says(t, server, to, "Das Buch hat sich geändert")
}

// Files naming different books are asked about on the page.
func TestBookEditPageMixed(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	testkit.Audio(t, filepath.Join(root, "Ann/Fog/b.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	begin()
	form := bookFormOf(says(t, server, editFog, `name="einbuch"`, "Sea", "Bob"))
	form.Set("titel", "Mist")
	_, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	says(t, server, to, "Bestätige zuerst")

	form.Set("einbuch", "1")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, `id="vorschau"`)
}

// A guessed field is named as such, and written when its box is ticked.
func TestBookEditPageGuessed(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	testkit.Audio(t, filepath.Join(root, "Ann/Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	begin()
	body := says(t, server, editFog, "Aus dem Ordnernamen", `name="autoren_tags"`)
	if strings.Contains(body, `name="titel_tags"`) {
		t.Error("the title is of the tags")
	}
	form := bookFormOf(body)
	form.Set("autoren_tags", "1")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, `id="vorschau"`, "ARTIST")
}

// An own picture that is not sent again stays, and the page says so.
func TestBookEditPageUpload(t *testing.T) {
	server, _, begin, _ := fixing(t, map[string]string{"Ann/Fog": "Old."})
	begin()
	form := bookFormOf(says(t, server, editFog))
	form.Set("bild", "upload")
	_, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	says(t, server, to, "Wähle zuerst ein Bild")

	sendBookEdit(t, server.URL, tokens[server], form, testkit.Cover(t))
	awaitEdit(t, server, `id="vorschau"`, "bleibt das Bild der Vorschau")
}

// Several series or parts lock the two fields, and the page says why.
func TestBookEditPageLocked(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	testkit.Audio(t, filepath.Join(root, "Ann/Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"},
		"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1", "7"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	begin()
	body := says(t, server, editFog, "Die Dateien nennen nicht alle dieselbe eine Reihe", "gehen auch Kommentare")
	for _, field := range []string{`name="reihe" disabled`, `name="teil" disabled`} {
		if !strings.Contains(body, field) {
			t.Errorf("no %s", field)
		}
	}

	// A browser sends no disabled field.
	form := bookFormOf(body)
	form.Del("reihe")
	form.Del("teil")
	form.Set("titel", "Mist")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, `id="vorschau"`, `name="reihe" disabled`)

	form.Set("teil", "2")
	_, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	says(t, server, to, "nicht geändert")
}

// editing serves a book of one series, Saga 1.
func editing(t *testing.T) (*httptest.Server, *books.Service, url.Values) {
	t.Helper()
	server, service, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	testkit.Audio(t, filepath.Join(root, "Ann/Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"},
		"SERIES": {"Saga"}, "SERIES-PART": {"1"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	begin()
	return server, service, bookFormOf(says(t, server, editFog))
}

// What other programs keep for series and part goes too; the preview says so.
func TestBookEditPageTwins(t *testing.T) {
	const twins = "andere Programme unter gleichem Namen"
	server, _, form := editing(t)
	form.Set("titel", "Mist")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	if body := awaitEdit(t, server, `id="vorschau"`); strings.Contains(body, twins) {
		t.Error("said of a title")
	}
	form.Set("teil", "2")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, `id="vorschau"`, twins)
}

// A part with a semicolon would read as two and lock the field: refused.
func TestBookEditPagePartList(t *testing.T) {
	server, _, form := editing(t)
	form.Set("teil", "1;7")
	_, to := sendBookEdit(t, server.URL, tokens[server], form, nil)
	says(t, server, to, "ohne Semikolon")
}

// Before a book is read anew the page does not claim anything of its files.
func TestBookEditPageUnread(t *testing.T) {
	server, service, _ := editing(t)
	for d, of := range bookServices {
		if of != service {
			continue
		}
		if _, err := d.Exec("UPDATE books SET said = ''"); err != nil {
			t.Fatal(err)
		}
	}
	body := says(t, server, editFog, "erst neu einlesen", `name="teil" disabled`)
	if strings.Contains(body, "Die Dateien nennen") {
		t.Error("claims to know the files")
	}
}

// Subtitle and publisher show on the page of the book and change like the rest.
func TestBookEditPagePublisher(t *testing.T) {
	server, service, begin, root := fixing(t, map[string]string{"Ann/Fog": "Old."})
	testkit.Audio(t, filepath.Join(root, "Ann/Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"},
		"SUBTITLE": {"A Novel"}, "PUBLISHER": {"Fog House"}})
	if _, err := service.Scan(t.Context(), "Novels & Plays", func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	begin()
	says(t, server, editShelf+"/buch/Ann/Fog", "A Novel", "Fog House")

	form := bookFormOf(says(t, server, editFog, `value="A Novel"`, `value="Fog House"`, "Untertitel", "Verlag"))
	form.Set("untertitel", "A Tale")
	form.Set("verlag", "Home")
	sendBookEdit(t, server.URL, tokens[server], form, nil)
	awaitEdit(t, server, `id="vorschau"`, "SUBTITLE", "A Tale", "PUBLISHER", "Home")
}
