package forge

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

const token = "the-token"

func asOwner(context.Context) (string, error) { return token, nil }

// serve answers by path; other paths are 404.
func serve(t *testing.T, answers map[string]http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		answer(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func text(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

func repoAt(t *testing.T, kind Kind, address string) Repo {
	t.Helper()
	repo, err := ParseRepo(kind, address)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestParseRepo(t *testing.T) {
	for _, c := range []struct {
		kind             Kind
		address          string
		base, path, page string
	}{
		{Gitea, " https://git.example.org/me/plugins.git ", "https://git.example.org", "me/plugins", "https://git.example.org/me/plugins"},
		{Gitea, "https://example.org/git/me/plugins/", "https://example.org/git", "me/plugins", "https://example.org/git/me/plugins"},
		{GitLab, "https://gitlab.com/a/b/c", "https://gitlab.com", "a/b/c", "https://gitlab.com/a/b/c"},
	} {
		got := repoAt(t, c.kind, c.address)
		if got.base != c.base || got.path != c.path || got.Address() != c.page {
			t.Errorf("%s: %+v", c.address, got)
		}
	}
	for _, address := range []string{"", "git.example.org/me/x", "https://git.example.org/me", "ssh://git@h/me/x",
		"https://me:secret@h/me/x", "https://h/me/../x", "https://h/me//x", "https://h/me/x?a=b"} {
		if _, err := ParseRepo(Gitea, address); !errors.Is(err, ErrAddress) {
			t.Errorf("%q: %v", address, err)
		}
	}
	if _, err := ParseRepo("svn", "https://h/me/x"); !errors.Is(err, ErrAddress) {
		t.Error("an unknown kind is taken")
	}
}

// The three servers say the same in three ways.
func TestReleasesAndLoad(t *testing.T) {
	file := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Accept") != "application/octet-stream" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		text("package")(w, r)
	}
	for kind, c := range map[Kind]struct{ list, body, file string }{
		Gitea: {"/api/v1/repos/me/plug%20ins/releases", `[
			{"tag_name":"a/1","published_at":"2027-01-01T00:00:00Z","assets":[{"name":"one.tar.gz","url":"http://elsewhere/x"}]},
			{"tag_name":"2","published_at":"2027-01-02T00:00:00Z","assets":[]},
			{"tag_name":"3","draft":true},{"tag_name":"4","prerelease":true}]`,
			"/me/plug%20ins/releases/download/a%2F1/one.tar.gz"},
		GitHub: {"/api/v3/repos/me/plug%20ins/releases", `[
			{"tag_name":"2","published_at":"2027-01-02T00:00:00Z","assets":[]},
			{"tag_name":"3","draft":true},{"tag_name":"4","prerelease":true},
			{"tag_name":"a/1","published_at":"2027-01-01T00:00:00Z","assets":[{"name":"one.tar.gz","url":"HOST/file"}]}]`, "/file"},
		GitLab: {"/api/v4/projects/me%2Fplug%20ins/releases", `[
			{"tag_name":"2","released_at":"2027-01-02T00:00:00Z","assets":{"count":1,"sources":[],"links":[]}},
			{"tag_name":"3","released_at":"2028-01-02T00:00:00Z","upcoming_release":true},
			{"tag_name":"a/1","released_at":"2027-01-01T00:00:00Z","assets":{"links":[{"name":"one.tar.gz","url":"HOST/file"}]}}]`, "/file"},
	} {
		t.Run(string(kind), func(t *testing.T) {
			host := ""
			server := serve(t, map[string]http.HandlerFunc{
				c.list: func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer "+token {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					text(strings.ReplaceAll(c.body, "HOST", host))(w, r)
				},
				c.file: file,
			})
			host = server.URL
			client := New(repoAt(t, kind, server.URL+"/me/plug%20ins"), asOwner, nil)
			list, err := client.Releases(context.Background())
			if err != nil || len(list) != 2 || list[0].Tag != "2" || list[1].Tag != "a/1" || len(list[1].Files) != 1 {
				t.Fatalf("%+v %v", list, err)
			}
			out := &bytes.Buffer{}
			if err := client.Load(context.Background(), list[1].Files[0], out, 7); err != nil || out.String() != "package" {
				t.Errorf("%q %v", out, err)
			}
			if err := client.Load(context.Background(), list[1].Files[0], &bytes.Buffer{}, 6); !errors.Is(err, ErrTooBig) {
				t.Errorf("one byte too many: %v", err)
			}
		})
	}
}

// The access goes to the server alone: not along with a redirect, nor to where
// a link of a release leads.
func TestAccessStays(t *testing.T) {
	var seen []string
	note := func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"), r.Header.Get("Referer"))
		text("package")(w, r)
	}
	other := serve(t, map[string]http.HandlerFunc{"/kept": note})
	server := serve(t, map[string]http.HandlerFunc{
		"/file": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/kept?key=secret", http.StatusFound)
		},
	})
	client := New(repoAt(t, GitLab, server.URL+"/me/x"), asOwner, nil)
	for _, address := range []string{server.URL + "/file", other.URL + "/kept"} {
		if err := client.Load(context.Background(), File{address: address}, &bytes.Buffer{}, 100); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(seen, ""); got != "" || len(seen) != 4 {
		t.Errorf("the other host got %q", seen)
	}
}

// A release of a server asked by https may link its files by http, where
// anybody on the way could swap package and checksum.
func TestLoadEncrypted(t *testing.T) {
	asked := false
	client := New(repoAt(t, GitLab, "https://git.example/me/x"), asOwner, &http.Client{Transport: trip(func(*http.Request) (*http.Response, error) {
		asked = true
		return nil, errors.New("not reached")
	})})
	err := client.Load(context.Background(), File{address: "http://files.example/p"}, &bytes.Buffer{}, 100)
	if !errors.Is(err, errPlain) || asked {
		t.Errorf("asked %v: %v", asked, err)
	}
}

// trip answers in the place of the network.
type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFollowRefuses(t *testing.T) {
	ask := func(address string) *http.Request {
		return httptest.NewRequest(http.MethodGet, address, nil)
	}
	if err := follow(ask("http://a/x"), []*http.Request{ask("https://a/x")}); !errors.Is(err, errRedirect) {
		t.Errorf("down to http: %v", err)
	}
	if err := follow(ask("https://a/x"), make4(ask("https://a/x"))); !errors.Is(err, errRedirect) {
		t.Errorf("too many: %v", err)
	}
}

func make4(r *http.Request) []*http.Request { return []*http.Request{r, r, r, r} }

func TestFailures(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   error
	}{
		"key":       {status(http.StatusUnauthorized), model.ErrKeyRefused},
		"no repo":   {status(http.StatusNotFound), ErrNoRepo},
		"too many":  {status(http.StatusTooManyRequests), model.ErrTooMany},
		"a website": {text("<html>"), ErrAnswer},
	} {
		server := serve(t, map[string]http.HandlerFunc{"/api/v1/repos/me/x/releases": c.answer})
		if _, err := New(repoAt(t, Gitea, server.URL+"/me/x"), nil, nil).Releases(context.Background()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	lost := errors.New("lost")
	server := serve(t, nil)
	_, err := New(repoAt(t, Gitea, server.URL+"/me/x"), func(context.Context) (string, error) { return "", lost }, nil).Releases(context.Background())
	if !errors.Is(err, lost) {
		t.Errorf("without an access: %v", err)
	}
}

// signInServer answers the exchange of a code or an old access, and notes what
// it was sent.
func signInServer(t *testing.T) (Login, *[]url.Values) {
	t.Helper()
	forms := &[]url.Values{}
	server := serve(t, map[string]http.HandlerFunc{"/login/oauth/access_token": func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		*forms = append(*forms, r.PostForm)
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("code") == "bad" {
			w.WriteHeader(http.StatusBadRequest)
			text(`{"error":"unauthorized_client","secret":"xyz"}`)(w, r)
			return
		}
		text(`{"access_token":"a2","refresh_token":"r2","token_type":"bearer","expires_in":3600}`)(w, r)
	}})
	return Login{Repo: repoAt(t, Gitea, server.URL+"/me/x"), ClientID: "id", Secret: "s", Return: "https://kontor/back"}, forms
}

func TestSignInAddress(t *testing.T) {
	login, _ := signInServer(t)
	attempt := NewAttempt()
	to, err := url.Parse(login.Address(attempt))
	if err != nil {
		t.Fatal(err)
	}
	if to.Path != "/login/oauth/authorize" || strings.Contains(to.String(), attempt.Verifier) {
		t.Errorf("address %s", to)
	}
	for key, want := range map[string]string{"state": attempt.State, "code_challenge_method": "S256", "scope": scope, "redirect_uri": login.Return} {
		if got := to.Query().Get(key); got != want {
			t.Errorf("%s is %q", key, got)
		}
	}
}

func TestRedeem(t *testing.T) {
	login, forms := signInServer(t)
	attempt := NewAttempt()
	grant, err := login.Redeem(context.Background(), nil, "good", attempt)
	if err != nil || grant.Access != "a2" || grant.Refresh != "r2" || time.Until(grant.Until) < 50*time.Minute {
		t.Fatalf("%+v %v", grant, err)
	}
	if sent := (*forms)[0]; sent.Get("code_verifier") != attempt.Verifier || sent.Get("client_secret") != "s" {
		t.Errorf("sent %v", sent)
	}
	if _, err := login.Redeem(context.Background(), nil, "bad", attempt); !errors.Is(err, ErrSignIn) || strings.Contains(err.Error(), "xyz") {
		t.Errorf("refused: %v", err)
	}
}

func TestRenew(t *testing.T) {
	login, forms := signInServer(t)
	if _, err := login.Renew(context.Background(), nil, Grant{Refresh: "r1"}); err != nil || (*forms)[0].Get("refresh_token") != "r1" {
		t.Errorf("renew: %v %v", *forms, err)
	}
	if _, err := login.Renew(context.Background(), nil, Grant{}); !errors.Is(err, ErrSignIn) {
		t.Errorf("nothing to renew with: %v", err)
	}
}

// A redirect nobody can read is not quoted: it may carry a key.
func TestRedirectNotQuoted(t *testing.T) {
	server := serve(t, map[string]http.HandlerFunc{"/file": func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://store.example:bad/x?sig=SECRET")
		w.WriteHeader(http.StatusFound)
	}})
	err := New(repoAt(t, Gitea, server.URL+"/me/x"), nil, nil).Load(context.Background(), File{address: server.URL + "/file"}, &bytes.Buffer{}, 100)
	if !errors.Is(err, errRedirect) || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("%v", err)
	}
}
