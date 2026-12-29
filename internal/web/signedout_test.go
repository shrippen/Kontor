package web_test

import (
	"net/http"
	"testing"
)

// No page of the owner is kept by the browser (#400).
func TestPagesNotKept(t *testing.T) {
	server := site(t)
	for _, path := range []string{"/", "/bibliothek", "/eingang", "/verlauf", "/wartung", "/wartung/zugang"} {
		req, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("Cache-Control"); res.StatusCode != http.StatusOK || got != "no-store" {
			t.Errorf("%s: %d, Cache-Control %q", path, res.StatusCode, got)
		}
	}
}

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
