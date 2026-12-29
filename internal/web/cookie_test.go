package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const (
	plainCookie   = "kontor_session"
	hostCookie    = "__Host-kontor_session"
	outCookie     = "kontor_out" // left by a sign-out
	hostOutCookie = "__Host-kontor_out"
)

type scheme string

const (
	overHTTP  scheme = "http"
	overHTTPS scheme = "https" // as a proxy in front says it
)

// ask sends one request with these sign-in cookies and does not follow.
func ask(t *testing.T, server *httptest.Server, by scheme, method, path string, form url.Values, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if by == overHTTPS {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// signedInBy signs in and returns the one cookie that came.
func signedInBy(t *testing.T, server *httptest.Server, by scheme) *http.Cookie {
	t.Helper()
	res := ask(t, server, by, http.MethodPost, "/anmelden", url.Values{"passwort": {password}})
	if res.StatusCode != http.StatusSeeOther || len(res.Cookies()) != 1 {
		t.Fatalf("sign-in over %s: %d, %v", by, res.StatusCode, res.Cookies())
	}
	return res.Cookies()[0]
}

// Over HTTPS the cookie has a name the browser takes only with Secure, Path=/
// and no Domain.
func TestCookieSet(t *testing.T) {
	server := site(t)
	for _, c := range []struct {
		by     scheme
		name   string
		out    string
		secure bool
	}{{overHTTP, plainCookie, outCookie, false}, {overHTTPS, hostCookie, hostOutCookie, true}} {
		in := signedInBy(t, server, c.by)
		out := ask(t, server, c.by, http.MethodPost, "/abmelden", nil, in).Cookies()
		if len(out) != 2 || out[0].MaxAge >= 0 || out[1].Name != c.out || out[1].MaxAge <= 0 {
			t.Fatalf("sign-out over %s: %v", c.by, out)
		}
		for _, got := range []*http.Cookie{in, out[0]} {
			if got.Name != c.name || got.Secure != c.secure || got.Path != "/" || got.Domain != "" ||
				!got.HttpOnly || got.SameSite != http.SameSiteLaxMode {
				t.Errorf("over %s: %s", c.by, got.Raw)
			}
		}
	}
}

// The mark of a sign-out goes with the next sign-in, else "back" would lead a
// signed-in owner away from the pages.
func TestCookieOutGoes(t *testing.T) {
	server := site(t)
	mark := &http.Cookie{Name: outCookie, Value: "1"}
	for _, cookie := range ask(t, server, overHTTP, http.MethodPost, "/anmelden", url.Values{"passwort": {password}}, mark).Cookies() {
		if cookie.Name == outCookie && cookie.MaxAge < 0 {
			return
		}
	}
	t.Error("the mark stays")
}

// Whose sign-in is over already leaves the mark as well.
func TestCookieOutOfEnded(t *testing.T) {
	server := site(t)
	// Any page can lead the browser there by GET.
	if got := ask(t, server, overHTTP, http.MethodGet, "/abmelden", nil).Cookies(); len(got) > 0 {
		t.Errorf("by GET: %v", got)
	}

	res := ask(t, server, overHTTP, http.MethodPost, "/abmelden", nil)
	got := res.Cookies()
	if res.Header.Get("Location") != "/anmelden" || len(got) != 1 || got[0].Name != outCookie || got[0].MaxAge <= 0 {
		t.Errorf("%d %v", res.StatusCode, got)
	}
}

// The sign-in page takes the mark from who is signed in, e.g. from a sign-out
// over HTTP while HTTPS is still signed in.
func TestCookieOutGoesSignedIn(t *testing.T) {
	server := site(t)
	sent := []*http.Cookie{{Name: plainCookie, Value: tokens[server]}, {Name: outCookie, Value: "1"}}
	got := ask(t, server, overHTTP, http.MethodGet, "/anmelden", nil, sent...).Cookies()
	if len(got) != 1 || got[0].Name != outCookie || got[0].MaxAge >= 0 {
		t.Errorf("%v", got)
	}
}

// Only the name that fits the request counts: a plain cookie, which a
// neighbour could plant, is nothing over HTTPS.
func TestCookieRead(t *testing.T) {
	server := site(t)
	for _, c := range []struct {
		by   scheme
		name string
		want int
	}{
		{overHTTP, plainCookie, http.StatusOK},
		{overHTTP, hostCookie, http.StatusSeeOther},
		{overHTTPS, hostCookie, http.StatusOK},
		{overHTTPS, plainCookie, http.StatusSeeOther},
	} {
		cookie := &http.Cookie{Name: c.name, Value: tokens[server]}
		if got := ask(t, server, c.by, http.MethodGet, "/", nil, cookie).StatusCode; got != c.want {
			t.Errorf("%s over %s: %d, want %d", c.name, c.by, got, c.want)
		}
	}
}

// Signing out over HTTPS also ends and removes a plain cookie that came along.
func TestCookieSignOutBoth(t *testing.T) {
	server := site(t)
	old, host := signedInBy(t, server, overHTTP), signedInBy(t, server, overHTTPS)

	var removed []string
	for _, cookie := range ask(t, server, overHTTPS, http.MethodPost, "/abmelden", nil, old, host).Cookies() {
		if cookie.MaxAge < 0 {
			removed = append(removed, cookie.Name)
		}
	}
	slices.Sort(removed)
	if want := []string{hostCookie, plainCookie}; !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}

	for by, cookie := range map[scheme]*http.Cookie{overHTTP: old, overHTTPS: host} {
		if got := ask(t, server, by, http.MethodGet, "/", nil, cookie).StatusCode; got != http.StatusSeeOther {
			t.Errorf("%s after signing out: %d", cookie.Name, got)
		}
	}
}

// A neighbour may put a cookie of the same name first; signing out still ends
// the real sign-in.
func TestCookieSignOutSameName(t *testing.T) {
	server := site(t)
	for _, c := range []struct {
		by, signedBy scheme // how one signs out, and where the cookie came from
	}{{overHTTP, overHTTP}, {overHTTPS, overHTTPS}, {overHTTPS, overHTTP}} {
		real := signedInBy(t, server, c.signedBy)
		sent := []*http.Cookie{{Name: real.Name, Value: "planted"}, real}
		// Only who is signed in gets to sign out.
		if c.by != c.signedBy {
			sent = append(sent, signedInBy(t, server, c.by))
		}
		ask(t, server, c.by, http.MethodPost, "/abmelden", nil, sent...)

		if got := ask(t, server, c.signedBy, http.MethodGet, "/", nil, real).StatusCode; got != http.StatusSeeOther {
			t.Errorf("%s after signing out over %s: %d", real.Name, c.by, got)
		}
	}
}

// Nor does such a cookie lock the owner out.
func TestCookieReadSameName(t *testing.T) {
	server := site(t)
	for by, name := range map[scheme]string{overHTTP: plainCookie, overHTTPS: hostCookie} {
		planted := &http.Cookie{Name: name, Value: "planted"}
		real := &http.Cookie{Name: name, Value: tokens[server]}
		if got := ask(t, server, by, http.MethodGet, "/", nil, planted, real).StatusCode; got != http.StatusOK {
			t.Errorf("%s behind a planted one over %s: %d", name, by, got)
		}
	}
}
