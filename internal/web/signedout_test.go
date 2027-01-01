package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Going back after signing out asks for the password again.
func TestBackSignedOutInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := signedIn(t, server, "/bibliothek")
	b.wait(`document.readyState === "complete" && document.querySelector("form[action='/abmelden'] button")`)
	b.eval(`document.querySelector("form[action='/abmelden'] button").click()`)
	b.wait(`location.pathname === "/anmelden" && document.readyState === "complete"`)
	b.eval(`history.back()`)
	b.wait(`location.pathname === "/anmelden" && document.querySelector("input[name=passwort]") && history.length > 1 && !document.querySelector(".cover-wall")`)
}

// What was typed and not sent is still there after "back": pages the browser
// must not keep would lose it (#403).
func TestBackKeepsTypedInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := signedIn(t, server, "/einstellungen/pfade")
	b.wait(`document.readyState === "complete" && document.querySelector("main textarea")`)
	b.eval(`document.querySelector("main textarea").value = "half typed"`)
	b.eval(`fetch("/stand").then((r) => r.text()).then(() => { document.title = "asked" })`)
	b.wait(`document.title === "asked"`)
	b.eval(`location.href = "/verlauf"`)
	b.wait(`location.pathname === "/verlauf" && document.readyState === "complete"`)
	b.eval(`history.back()`)
	b.wait(`location.pathname === "/einstellungen/pfade" && document.querySelector("main textarea")?.value === "half typed"`)
}

// The page names the mark that a sign-out of this request leaves: behind a
// proxy that does not tell of HTTPS the browser knows more than the server.
func TestPageNamesMark(t *testing.T) {
	server := site(t)
	for by, name := range map[scheme][2]string{overHTTP: {plainCookie, outCookie}, overHTTPS: {hostCookie, hostOutCookie}} {
		req := httptest.NewRequest(http.MethodGet, "/verlauf", nil)
		req.Header.Set("X-Forwarded-Proto", string(by))
		req.AddCookie(&http.Cookie{Name: name[0], Value: tokens[server]})
		out := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(out, req)
		if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `data-mark="`+name[1]+`"`) {
			t.Errorf("over %s: %d, no mark %q", by, out.Code, name[1])
		}
	}
}
