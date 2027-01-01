package forge

import (
	"context"
	"errors"
	"net/http"
	"time"

	"golang.org/x/oauth2"
)

// Sign-in by OAuth at Gitea or Forgejo: the authorization code flow with PKCE.
//
//	Login.Address(attempt) ─► server ─► back with a code ─► Redeem ─► Grant
//	                                        Grant.Access runs out ─► Renew ─► Grant

// scope is the right to read repositories, no more. A Gitea before 1.23 knows
// none and gives every right the owner has.
const scope = "read:repository"

// ErrSignIn means the server did not give or renew the access: the owner has
// to sign in again.
var ErrSignIn = errors.New("the Git server gives no access any more")

// Login is Kontor as an application the owner registered at the server.
type Login struct {
	Repo             Repo
	ClientID, Secret string // no secret: a public client
	Return           string // the address the server sends back to
}

// Attempt ties one sign-in together: the server hands State back, and only who
// knows Verifier can redeem the code.
type Attempt struct{ State, Verifier string }

// NewAttempt makes the random values of one sign-in.
func NewAttempt() Attempt {
	return Attempt{State: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier()}
}

// Grant is the access a sign-in gave.
type Grant struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh,omitempty"`
	Until   time.Time `json:"until"`
}

func (l Login) config() *oauth2.Config {
	base := l.Repo.base + "/login/oauth/"
	return &oauth2.Config{ClientID: l.ClientID, ClientSecret: l.Secret, RedirectURL: l.Return, Scopes: []string{scope},
		Endpoint: oauth2.Endpoint{AuthURL: base + "authorize", TokenURL: base + "access_token", AuthStyle: oauth2.AuthStyleInParams}}
}

// Address is where the owner says yes.
func (l Login) Address(a Attempt) string {
	return l.config().AuthCodeURL(a.State, oauth2.S256ChallengeOption(a.Verifier))
}

// Redeem turns the code the server sent back into an access.
func (l Login) Redeem(ctx context.Context, client *http.Client, code string, a Attempt) (Grant, error) {
	token, err := l.config().Exchange(asked(ctx, client), code, oauth2.VerifierOption(a.Verifier))
	return granted(token, err)
}

// Renew asks for a new access. The server may take the old one back with it,
// so the new one has to be kept.
func (l Login) Renew(ctx context.Context, client *http.Client, old Grant) (Grant, error) {
	if old.Refresh == "" {
		return Grant{}, ErrSignIn
	}
	token, err := l.config().TokenSource(asked(ctx, client), &oauth2.Token{RefreshToken: old.Refresh}).Token()
	return granted(token, err)
}

// asked has oauth2 use this client, with an end and no redirects: one would
// take the secret along.
func asked(ctx context.Context, client *http.Client) context.Context {
	own := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}
	if client != nil {
		own.Transport = client.Transport
	}
	return context.WithValue(ctx, oauth2.HTTPClient, &own)
}

// granted reads the answer. An error of oauth2 quotes it, and it may hold an
// access: only its kind goes on.
func granted(token *oauth2.Token, err error) (Grant, error) {
	refused := (*oauth2.RetrieveError)(nil)
	switch {
	case errors.As(err, &refused) && refused.Response != nil && refused.Response.StatusCode < http.StatusInternalServerError:
		return Grant{}, ErrSignIn
	case errors.As(err, &refused):
		return Grant{}, ErrAnswer
	case err != nil:
		return Grant{}, withoutAddress(err)
	}
	return Grant{Access: token.AccessToken, Refresh: token.RefreshToken, Until: token.Expiry}, nil
}
