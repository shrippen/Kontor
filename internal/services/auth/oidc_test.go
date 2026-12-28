package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/oidc"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const returnTo = "https://kontor.example.org/anmelden/oidc/zurueck"

// atProvider is a service that lets these in through a pretended provider.
func atProvider(t *testing.T, allowed ...string) (*Service, *testkit.Provider) {
	t.Helper()
	p := testkit.NewProvider(t)
	s := newService(t)
	s.UseProvider(oidc.New(oidc.Config{Issuer: p.URL, ClientID: p.ClientID, Secret: p.Secret, Return: returnTo}), allowed)
	return s, p
}

// visit follows the way to the provider and returns what it sends back with.
func visit(t *testing.T, address string) (state, code string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.String(), returnTo+"?") {
		t.Fatalf("back to %q: %v", back, err)
	}
	return back.Query().Get("state"), back.Query().Get("code")
}

// through is one sign-in from begin to end.
func through(t *testing.T, s *Service) (string, error) {
	t.Helper()
	address, cookie, err := s.BeginOIDC(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, code := visit(t, address)
	return s.FinishOIDC(context.Background(), cookie, state, code)
}

func TestOIDCSignIn(t *testing.T) {
	for _, allowed := range []string{"ann-7", "ann@example.org", "Ann@Example.ORG"} {
		s, _ := atProvider(t, "someone else", allowed)
		token, err := through(t, s)
		if err != nil {
			t.Fatalf("%s: %v", allowed, err)
		}
		// The same sign-in as the password's.
		if ok, err := s.SignedIn(token); !ok || err != nil {
			t.Errorf("%s: signed in %v %v", allowed, ok, err)
		}
		if err := s.SignOut(token); err != nil {
			t.Fatal(err)
		}
		if ok, _ := s.SignedIn(token); ok {
			t.Error("still signed in")
		}
	}
}

// What the browser is sent with: PKCE, state, nonce and the fixed way back.
func TestOIDCAddress(t *testing.T) {
	s, p := atProvider(t, "ann-7")
	address, cookie, err := s.BeginOIDC(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	q := found.Query()
	if !strings.HasPrefix(address, p.URL+"/authorize?") || q.Get("response_type") != "code" || q.Get("redirect_uri") != returnTo ||
		q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) < 40 || len(q.Get("state")) < 26 || len(q.Get("nonce")) < 26 {
		t.Error(address)
	}
	if len(cookie) < 26 || strings.Contains(address, cookie) || strings.Contains(address, p.Secret) {
		t.Errorf("cookie %q in %q", cookie, address)
	}
}

// Each attack on the ID token is turned away.
func TestOIDCBadToken(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		claims map[string]any
		token  func(*testkit.Provider) func(map[string]any) string
		want   error
		says   string
	}{
		"nonce":         {claims: map[string]any{"nonce": "another"}, want: ErrProvider, says: "nonce"},
		"no nonce":      {claims: map[string]any{"nonce": nil}, want: ErrProvider, says: "nonce"},
		"issuer":        {claims: map[string]any{"iss": "https://evil.example.org"}, want: ErrProvider, says: "different provider"},
		"audience":      {claims: map[string]any{"aud": "another"}, want: ErrProvider, says: "audience"},
		"azp":           {claims: map[string]any{"aud": []string{"kontor", "another"}, "azp": "another"}, want: ErrProvider, says: "azp"},
		"two audiences": {claims: map[string]any{"aud": []string{"kontor", "another"}}, want: ErrProvider, says: "azp"},
		"expired":       {claims: map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}, want: ErrProvider, says: "expired"},
		"signature": {token: func(p *testkit.Provider) func(map[string]any) string {
			return func(claims map[string]any) string { return p.Sign(claims, other) }
		}, want: ErrProvider, says: "signature"},
		"alg none":              {token: func(p *testkit.Provider) func(map[string]any) string { return p.Unsigned }, want: ErrProvider, says: "alg"},
		"stranger":              {claims: map[string]any{"sub": "eve-1", "email": "eve@example.org"}, want: ErrNotAllowed},
		"unverified email":      {claims: map[string]any{"sub": "eve-1", "email_verified": false}, want: ErrNotAllowed},
		"verified as text":      {claims: map[string]any{"sub": "eve-1", "email_verified": "true"}, want: ErrNotAllowed},
		"address as sub":        {claims: map[string]any{"sub": "ann@example.org", "email_verified": false}, want: ErrNotAllowed},
		"nothing said of email": {claims: map[string]any{"sub": "eve-1", "email_verified": nil}, want: ErrNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			s, p := atProvider(t, "ann@example.org", "")
			p.Set(c.claims)
			if c.token != nil {
				p.Token = c.token(p)
			}
			token, err := through(t, s)
			if token != "" || !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("token %q: %v", token, err)
			}
		})
	}
}

// A way back counts once, for the browser that began it, with its state, and
// not for long.
func TestOIDCAttempt(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	ctx := context.Background()
	begin := func() (cookie, state, code string) {
		address, cookie, err := s.BeginOIDC(ctx)
		if err != nil {
			t.Fatal(err)
		}
		state, code = visit(t, address)
		return cookie, state, code
	}
	refused := func(what, cookie, state, code string) {
		t.Helper()
		if token, err := s.FinishOIDC(ctx, cookie, state, code); token != "" || !errors.Is(err, ErrAttempt) {
			t.Errorf("%s: %q %v", what, token, err)
		}
	}

	cookie, state, code := begin()
	otherCookie, otherState, otherCode := begin()
	refused("no cookie", "", state, code)
	refused("another state", cookie, otherState, code)
	refused("after a wrong state", cookie, state, code)
	refused("another browser's state", otherCookie, state, otherCode)

	cookie, state, code = begin()
	if _, err := s.FinishOIDC(ctx, cookie, state, code); err != nil {
		t.Fatal(err)
	}
	refused("used again", cookie, state, code)

	cookie, state, code = begin()
	now := time.Now()
	s.now = func() time.Time { return now.Add(AttemptLasting) }
	refused("too old", cookie, state, code)
}

// The code of one attempt is no use in another: its verifier differs (PKCE).
func TestOIDCStolenCode(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	ctx := context.Background()
	address, _, err := s.BeginOIDC(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, stolen := visit(t, address)
	address, cookie, err := s.BeginOIDC(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := visit(t, address)

	_, err = s.FinishOIDC(ctx, cookie, state, stolen)
	if !errors.Is(err, ErrProvider) || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err) // nor may the answer's body come along
	}
}

func TestOIDCAllowsNobody(t *testing.T) {
	s, _ := atProvider(t)
	if _, door := s.Provider(); door != DoorNobody {
		t.Errorf("door %v", door)
	}
	if _, _, err := s.BeginOIDC(context.Background()); !errors.Is(err, ErrNoProvider) {
		t.Errorf("began: %v", err)
	}
	if s.mayEnter(oidc.Person{Subject: "ann-7", Verified: true}) {
		t.Error("an empty list lets one in")
	}
}

// A provider that is away fails its own sign-in only, and is asked again.
func TestOIDCAway(t *testing.T) {
	s := newService(t)
	client := oidc.New(oidc.Config{Issuer: "http://127.0.0.1:1", ClientID: "kontor", Return: returnTo})
	s.UseProvider(client, []string{"ann-7"})
	for range 2 {
		if _, _, err := s.BeginOIDC(context.Background()); !errors.Is(err, ErrProvider) {
			t.Errorf("%v", err)
		}
	}
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Errorf("the password: %v", err)
	}
}

// No more than attemptLimit wait, the newest among them.
func TestOIDCAttemptsBounded(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	start := time.Now()
	for i := range attemptLimit + 5 {
		s.keep(numbered("cookie", i).Name, attempt{until: start.Add(AttemptLasting + time.Duration(i))})
	}
	if n := len(s.oidc.attempts); n != attemptLimit {
		t.Errorf("%d kept", n)
	}
	if _, ok := s.take(numbered("cookie", attemptLimit+4).Name); !ok {
		t.Error("the newest is gone")
	}
}

// A sign-in from the provider holds only while oidc.allowed still names the
// person; the password's does not depend on it.
func TestOIDCNoLongerAllowed(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	if err := s.SetPassword("long enough pass"); err != nil {
		t.Fatal(err)
	}
	byPassword, err := s.SignIn(here, "long enough pass")
	if err != nil {
		t.Fatal(err)
	}
	token, err := through(t, s)
	if err != nil {
		t.Fatal(err)
	}

	without := New(s.repo) // oidc is gone from kontor.yaml
	others, none := New(s.repo), New(s.repo)
	others.UseProvider(s.oidc.client, []string{"bob"})
	none.UseProvider(s.oidc.client, nil)
	moved := New(s.repo) // the same "sub" at another issuer is someone else
	moved.UseProvider(oidc.New(oidc.Config{Issuer: "https://other.example.org"}), []string{"ann-7"})
	for name, after := range map[string]*Service{"no oidc": without, "another person": others, "nobody": none, "another issuer": moved} {
		if ok, err := after.SignedIn(token); ok || err != nil {
			t.Errorf("%s: still signed in %v %v", name, ok, err)
		}
		if ok, err := after.SignedIn(byPassword); !ok || err != nil {
			t.Errorf("%s: password's sign-in %v %v", name, ok, err)
		}
	}
	if ok, _ := s.SignedIn(token); !ok {
		t.Error("the allowed one is out")
	}
}

// A token made in a sign-in from the provider holds as long as such a sign-in
// would; one made with the password or in the command line always does.
func TestTokenNoLongerAllowed(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	session, err := through(t, s)
	if err != nil {
		t.Fatal(err)
	}
	hers, err := s.NewToken("hers", model.TokenWrites, session)
	if err != nil {
		t.Fatal(err)
	}
	console, err := s.NewToken("console", model.TokenReads, "")
	if err != nil {
		t.Fatal(err)
	}

	barred := New(s.repo)
	barred.UseProvider(s.oidc.client, []string{"bob"})
	for name, c := range map[string]struct {
		at     *Service
		hers   model.TokenRight
		listed bool
	}{"allowed": {s, model.TokenWrites, false}, "another person": {barred, "", true}, "no oidc": {New(s.repo), "", true}} {
		if may, err := c.at.TokenMay(hers); may != c.hers || err != nil {
			t.Errorf("%s: hers may %q, %v", name, may, err)
		}
		if may, err := c.at.TokenMay(console); may != model.TokenReads || err != nil {
			t.Errorf("%s: that of the console may %q, %v", name, may, err)
		}
		if list, err := c.at.Tokens(); err != nil || len(list) != 2 || list[0].Barred != c.listed || list[1].Barred {
			t.Errorf("%s: listed %+v, %v", name, list, err)
		}
	}
	if _, err := barred.NewToken("late", model.TokenReads, session); !errors.Is(err, ErrSignedOut) {
		t.Errorf("made after all: %v", err)
	}
}

// Signed out while the token is made, it is refused or hers, never the
// password's.
func TestTokenWhileSigningOut(t *testing.T) {
	s, _ := atProvider(t, "ann-7")
	session, err := through(t, s)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { // asked once the session was read
		if err := s.SignOut(session); err != nil {
			t.Error(err)
		}
		return time.Now()
	}
	if _, err := s.NewToken("hers", model.TokenWrites, session); err != nil && !errors.Is(err, ErrSignedOut) {
		t.Fatal(err)
	}
	list, err := s.Tokens()
	if err != nil || slices.ContainsFunc(list, func(one model.Token) bool { return one.Person == byPassword }) {
		t.Errorf("the password's: %+v, %v", list, err)
	}
}

// Beginning sign-ins and wrong tokens are braked like wrong passwords, each
// for itself and only for who does it.
func TestBrakes(t *testing.T) {
	s := newService(t)
	other := Sender{Name: "192.0.2.77"}
	for name, try := range map[string]func(Sender) bool{"begin": s.MayBegin, "token": s.MayMiss} {
		for range failLimit {
			if !try(here) {
				t.Fatalf("%s: braked early", name)
			}
		}
		if try(here) {
			t.Errorf("%s: no brake", name)
		}
		if !try(other) {
			t.Errorf("%s: another sender is braked", name)
		}
	}
	if len(s.fails) != 0 {
		t.Error("counted against the password")
	}

	// Past totalLimit senders, a new one still gets through.
	for i := range totalLimit + 1 {
		if !s.MayBegin(Sender{Name: fmt.Sprintf("sender %d", i)}) {
			t.Fatalf("sender %d is locked out by the others", i)
		}
	}
	s.Arrived(here)
	if !s.MayBegin(here) {
		t.Error("still braked after arriving")
	}
}
