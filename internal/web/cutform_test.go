package web_test

import (
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

// cutOff sends a form of which only sent arrives before the deadline of its
// body, signed in, and returns the answer.
func cutOff(server *httptest.Server, path, sent string) *httptest.ResponseRecorder {
	body := io.MultiReader(strings.NewReader(sent), iotest.ErrReader(os.ErrDeadlineExceeded))
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	out := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(out, req)
	return out
}

// saysCutOff tells whether the answer is that of a form that did not arrive.
func saysCutOff(out *httptest.ResponseRecorder) bool {
	return out.Code == http.StatusBadRequest && refusedWith(out.Body.String(), "the form did not arrive whole")
}

// refusedWith tells whether an error page holds these words as the original.
func refusedWith(page, words string) bool {
	return strings.Contains(page, `<code class="break">`+words+`</code>`)
}

// A form cut off by the deadline is answered with that, not with what its
// missing fields would mean.
func TestFormCutOff(t *testing.T) {
	server := site(t)
	for _, path := range formPaths {
		if out := cutOff(server, path, "change=5"); !saysCutOff(out) {
			t.Errorf("%s: %d %q %q", path, out.Code, out.Header().Get("Location"), firstLine(out.Body.String()))
		}
	}
}

// formPaths are the addresses that take a form, but the upload.
var formPaths = []string{
	"/anmelden",
	"/hoerbuecher/x/reihen",
	"/wartung/umgewandelt/ausblenden",
	"/wartung/klang/ausblenden",
	"/wartung/qualitaet/ausblenden",
	"/eingang/hoerbuch/einlagern",
	"/eingang/hoerbuch/abbrechen",
	"/hoerbuecher/x/wartung/zuruecknehmen",
	"/kuenstler/suchen",
	"/kuenstler/ausblenden",
	"/kuenstler/x/holen",
	"/wartung/eintraege/ausblenden",
	"/eingang/vorschau",
	"/eingang/einlagern",
	"/eingang/quelle",
	"/eingang/teilen",
	"/verlauf/1/zuruecknehmen",
	"/verlauf/1/erneut",
	"/tags-schreiben/x",
	"/nachschub/suchen",
	"/nachschub/holen",
	"/nachschub/adresse",
	"/nachschub/treffer",
	"/eingang/eintragen",
	"/eingang/eintragen/lesen",
	"/eingang/eintragen/behalten",
	"/eingang/eintragen/discogs",
	"/eingang/eintragen/uebernehmen",
	"/eingang/eintragen/vergessen",
	"/eingang/eintragen/vgmdb",
	"/eingang/hoerbuch/vorschau",
	"/eingang/hoerbuch/suchen",
	"/eingang/hoerbuch/speichern",
	"/eingang/hoerbuch/holen",
	"/eingang/hoerbuch/uebernehmen",
	"/eingang/hoerbuch/eigenes",
	"/hoerbuecher/x/wartung/texte",
	"/hoerbuecher/x/wartung/verschieben",
	"/kuenstler/beobachten",
	"/kuenstler/x/profil",
	"/einstellungen/pfade",
	"/einstellungen/pfade-speichern",
	"/eingang/vorschau-alle",
	"/eingang/einlagern-alle",
	"/eingang/verschieben-alle",
	"/eingang/loeschen-alle",
	"/eingang/suchen-alle",
	"/tags/x",
	"/einstellungen/plugins/plugin/x/speichern",
	"/eingang/eintragen/speichern",
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// A sign-in cut off counts as no wrong password, even with the right one
// sent, and is not checked: right and wrong are answered alike. A whole wrong
// one counts, however many are cut off in between.
func TestSignInCutOff(t *testing.T) {
	server := site(t)
	signIn := func(word string) int {
		return post(t, server, "/anmelden", url.Values{"passwort": {word}}, "")
	}
	cuts := func() {
		right, wrong := cutOff(server, "/anmelden", url.Values{"passwort": {password}}.Encode()), cutOff(server, "/anmelden", "passwort=guess")
		if !saysCutOff(right) || !saysCutOff(wrong) || right.Body.String() != wrong.Body.String() || right.Header().Get("Set-Cookie") != "" {
			t.Fatalf("cut off: right %d, wrong %d", right.Code, wrong.Code)
		}
	}

	// More of them than wrong passwords are allowed.
	for range 10 {
		cuts()
	}
	if code := signIn(password); code != http.StatusSeeOther {
		t.Fatalf("right password after cut forms: %d", code)
	}

	for i := range 5 {
		cuts()
		if code := signIn("guess"); code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: %d", i+1, code)
		}
	}
	cuts()
	if code := signIn(password); code != http.StatusTooManyRequests {
		t.Errorf("after five wrong passwords: %d", code)
	}
}

// sendAs sends a form of a kind, signed in, and returns the answer.
func sendAs(server *httptest.Server, path, kind, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", kind)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	out := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(out, req)
	return out
}

// multipartForm is a whole form as curl -F sends it.
func multipartForm(field, value string) (kind, body string) {
	var out strings.Builder
	form := multipart.NewWriter(&out)
	_ = form.WriteField(field, value) // a Builder takes all
	_ = form.Close()
	return form.FormDataContentType(), out.String()
}

// Forms come URL-encoded; a multipart one is turned away as such.
func TestFormMultipart(t *testing.T) {
	server := site(t)
	kind, body := multipartForm("change", "5")
	for _, path := range formPaths {
		out := sendAs(server, path, kind, body)
		if out.Code != http.StatusUnsupportedMediaType || !refusedWith(out.Body.String(), "a multipart form is not taken here") {
			t.Errorf("%s: %d %q", path, out.Code, firstLine(out.Body.String()))
		}
	}
}

// A sign-in refused for its form counts as no wrong password and checks none.
func TestSignInRefused(t *testing.T) {
	const urlencoded = "application/x-www-form-urlencoded"
	server := site(t)
	signIn := func(word string) int {
		return post(t, server, "/anmelden", url.Values{"passwort": {word}}, "")
	}
	rightKind, right := multipartForm("passwort", password)
	wrongKind, wrong := multipartForm("passwort", "guess")
	long := "&more=" + strings.Repeat("x", 8<<10)

	for _, c := range []struct {
		name, kind, right, wrong string
		status                   int
		says                     string
	}{
		{"multipart", rightKind, right, "", http.StatusUnsupportedMediaType, "a multipart form is not taken here"},
		{"multipart guess", wrongKind, wrong, "", http.StatusUnsupportedMediaType, "a multipart form is not taken here"},
		{"too large", urlencoded, url.Values{"passwort": {password}}.Encode() + long, "passwort=guess" + long, http.StatusRequestEntityTooLarge, "the form is too large"},
		{"garbled", urlencoded, url.Values{"passwort": {password}}.Encode() + "&%zz", "passwort=guess&%zz", http.StatusBadRequest, "the form cannot be read"},
	} {
		// More of them than wrong passwords are allowed.
		for range 10 {
			for _, body := range []string{c.right, c.wrong} {
				if body == "" {
					continue
				}
				out := sendAs(server, "/anmelden", c.kind, body)
				if out.Code != c.status || !refusedWith(out.Body.String(), c.says) || out.Header().Get("Set-Cookie") != "" {
					t.Fatalf("%s: %d %q", c.name, out.Code, firstLine(out.Body.String()))
				}
			}
		}
		if code := signIn(password); code != http.StatusSeeOther {
			t.Fatalf("right password after %s: %d", c.name, code)
		}
	}
}
