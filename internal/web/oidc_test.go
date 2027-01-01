package web_test

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/drivers/oidc"
	"kontor/internal/testkit"
)

// withProvider is a site that lets these in through a pretended provider. The
// way back is set once the server has its address.
func withProvider(t *testing.T, allowed ...string) (*httptest.Server, *testkit.Provider) {
	t.Helper()
	p := testkit.NewProvider(t)
	server := site(t)
	signIns[server].UseProvider(oidc.New(oidc.Config{Issuer: p.URL, ClientID: p.ClientID, Secret: p.Secret,
		Return: server.URL + "/anmelden/oidc/zurueck"}), allowed)
	return server, p
}

// browser keeps cookies and notes each address it is led to.
func browser(t *testing.T, seen *[]*url.URL) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		*seen = append(*seen, req.URL)
		return nil
	}}
}

func follow(t *testing.T, client *http.Client, address string) (*http.Response, string) {
	t.Helper()
	res, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

// The button leads to the provider and back to the shelf, signed in, whatever
// the address says about where to go.
func TestOIDCPages(t *testing.T) {
	server, _ := withProvider(t, "ann-7")
	var seen []*url.URL
	client := browser(t, &seen)

	if _, body := follow(t, client, server.URL+"/anmelden"); !strings.Contains(body, `href="/anmelden/oidc"`) {
		t.Fatalf("no button:\n%s", body)
	}
	res, body := follow(t, client, server.URL+"/anmelden/oidc?next=https://evil.example.org")
	if res.StatusCode != http.StatusOK || res.Request.URL.Path != "/" || !strings.Contains(body, "Fog &amp; Sea") {
		t.Fatalf("%d at %s", res.StatusCode, res.Request.URL)
	}
	if len(seen) != 3 || seen[2].String() != server.URL+"/" {
		t.Errorf("led to %v", seen)
	}
	if res, _ := follow(t, client, server.URL+"/bibliothek"); res.Request.URL.Path != "/bibliothek" {
		t.Errorf("not signed in: %s", res.Request.URL)
	}

	// The same way back once more, by the same browser: used.
	if res, body := follow(t, client, seen[1].String()); res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "begun elsewhere") && !strings.Contains(body, "woanders") {
		t.Errorf("again: %d %s", res.StatusCode, body)
	}
}

// A way back in another browser signs nobody in: its cookie is missing.
func TestOIDCOtherBrowser(t *testing.T) {
	server, _ := withProvider(t, "ann-7")
	var seen []*url.URL
	first := browser(t, &seen)
	first.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		seen = append(seen, req.URL)
		if req.URL.Path == "/anmelden/oidc/zurueck" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	follow(t, first, server.URL+"/anmelden/oidc")
	if len(seen) != 2 {
		t.Fatalf("led to %v", seen)
	}

	var others []*url.URL
	other := browser(t, &others)
	res, _ := follow(t, other, seen[1].String())
	if res.StatusCode != http.StatusBadRequest || len(res.Cookies()) > 1 {
		t.Errorf("%d %v", res.StatusCode, res.Cookies())
	}
	if res, _ := follow(t, other, server.URL+"/bibliothek"); res.Request.URL.Path != "/anmelden" {
		t.Errorf("signed in: %s", res.Request.URL)
	}
}

func TestOIDCRefusedPage(t *testing.T) {
	server, _ := withProvider(t, "someone else")
	var seen []*url.URL
	client := browser(t, &seen)
	res, _ := follow(t, client, server.URL+"/anmelden/oidc")
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("%d", res.StatusCode)
	}
	if res, _ := follow(t, client, server.URL+"/bibliothek"); res.Request.URL.Path != "/anmelden" {
		t.Errorf("signed in: %s", res.Request.URL)
	}
}

// Without anyone allowed the page says so and offers no button; without a
// provider there is neither, and no way in by its address.
func TestOIDCNobodyAndNone(t *testing.T) {
	server, _ := withProvider(t)
	var seen []*url.URL
	client := browser(t, &seen)
	if _, body := follow(t, client, server.URL+"/anmelden"); !strings.Contains(body, "Anmeldung und Netz") || strings.Contains(body, "/anmelden/oidc") {
		t.Errorf("page:\n%s", body)
	}
	for _, s := range []*httptest.Server{server, site(t)} {
		if res, _ := follow(t, client, s.URL+"/anmelden/oidc"); res.StatusCode != http.StatusNotFound {
			t.Errorf("%d", res.StatusCode)
		}
	}
}

// Who begins again and again is held back; a picture on another site that
// points at the start counts for nothing.
func TestOIDCBrake(t *testing.T) {
	server, _ := withProvider(t, "ann-7")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	begin := func(dest string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/anmelden/oidc", nil)
		req.Header.Set("Sec-Fetch-Dest", dest)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for range 20 {
		if got := begin("image"); got != http.StatusForbidden {
			t.Fatalf("as a picture: %d", got)
		}
	}
	for i := range 5 {
		if got := begin("document"); got != http.StatusSeeOther {
			t.Fatalf("begin %d: %d", i, got)
		}
	}
	if got := begin("document"); got != http.StatusTooManyRequests {
		t.Errorf("sixth begin: %d", got)
	}
}

// A token made on the page by who came from the provider is theirs: struck from
// oidc.allowed, it opens nothing and the page says so.
func TestOIDCTokenPage(t *testing.T) {
	server, p := withProvider(t, "ann-7")
	var seen []*url.URL
	client := browser(t, &seen)
	follow(t, client, server.URL+"/anmelden/oidc")

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/wartung/zugang", strings.NewReader("name=hers"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	secret := shownSecret.FindString(string(body))
	if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", secret, ""); res.StatusCode != http.StatusOK {
		t.Fatalf("the new token %q: %d", secret, res.StatusCode)
	}

	signIns[server].UseProvider(oidc.New(oidc.Config{Issuer: p.URL}), []string{"bob"})
	if res, _ := call(t, server, http.MethodGet, "/api/v1/albums", secret, ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("hers after all: %d", res.StatusCode)
	}
	if _, page := get(t, server, "/wartung/zugang", "de"); !strings.Contains(page, "gilt nicht mehr") {
		t.Errorf("the page does not tell:\n%s", page)
	}
}
