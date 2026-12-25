package web_test

import (
	"io"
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

// saysCutOff tells whether the answer names the error of reading the body.
func saysCutOff(out *httptest.ResponseRecorder) bool {
	return out.Code == http.StatusBadRequest && strings.Contains(out.Body.String(), os.ErrDeadlineExceeded.Error())
}

// A form cut off by the deadline is answered with that, not with what its
// missing fields would mean.
func TestFormCutOff(t *testing.T) {
	server := site(t)
	for _, path := range []string{
		"/anmelden",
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
	} {
		if out := cutOff(server, path, "change=5"); !saysCutOff(out) {
			t.Errorf("%s: %d %q %q", path, out.Code, out.Header().Get("Location"), firstLine(out.Body.String()))
		}
	}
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
