// Package oidc signs a person in at an OpenID Connect provider (A-08): the
// authorization code flow with PKCE. go-oidc and x/oauth2 do the protocol.
//
//	Address(attempt) ─► provider ─► back with a code ─► Redeem(code, attempt)
//	                                                     token, checked ─► Person
package oidc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// timeout ends a request to the provider.
const timeout = 10 * time.Second

var (
	errNoToken = errors.New("the provider sent no ID token")
	errNonce   = errors.New("the ID token is of another sign-in (nonce)")
	errParty   = errors.New("the ID token was issued to another client (azp)")
)

// Config says which provider to ask, and as whom.
type Config struct {
	Issuer, ClientID, Secret string
	Return                   string // the address the provider sends back to
}

// Attempt is what ties one sign-in together. The provider must hand State back
// and put Nonce into the token; only who knows Verifier can redeem the code.
type Attempt struct{ State, Nonce, Verifier string }

// NewAttempt makes the random values of one sign-in.
func NewAttempt() Attempt {
	return Attempt{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}
}

// Person is who the provider says signed in.
type Person struct {
	Subject  string
	Email    string
	Verified bool // the provider has checked that the address is theirs
}

// Client talks to one provider. It asks for the provider's addresses at the
// first sign-in, so one that is away holds up nothing else.
type Client struct {
	config Config
	http   *http.Client

	mu    sync.Mutex
	found *oidc.Provider // nil until it answered once
}

// New returns the client; it asks nothing yet.
func New(config Config) *Client {
	return &Client{config: config, http: &http.Client{Timeout: timeout}}
}

// Issuer is the provider as kontor.yaml names it.
func (c *Client) Issuer() string { return c.config.Issuer }

// Name is the host of the provider, for the button.
func (c *Client) Name() string {
	issuer, err := url.Parse(c.config.Issuer)
	if err != nil {
		return c.config.Issuer
	}
	return issuer.Host
}

// Address is where the browser goes to sign in.
func (c *Client) Address(ctx context.Context, a Attempt) (string, error) {
	_, config, err := c.provider(ctx)
	if err != nil {
		return "", err
	}
	return config.AuthCodeURL(a.State, oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)), nil
}

// Redeem gets the ID token for a code and returns whom it names, once the
// signature, issuer, audience, expiry and nonce are right.
func (c *Client) Redeem(ctx context.Context, code string, a Attempt) (Person, error) {
	provider, config, err := c.provider(ctx)
	if err != nil {
		return Person{}, err
	}
	ctx = oidc.ClientContext(ctx, c.http)
	token, err := config.Exchange(ctx, code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return Person{}, plain(err)
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return Person{}, errNoToken
	}
	id, err := provider.Verifier(&oidc.Config{ClientID: c.config.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Person{}, err
	}
	if id.Nonce != a.Nonce {
		return Person{}, errNonce
	}
	return c.person(id)
}

// person reads the claims. go-oidc leaves "azp" to the caller: with several
// audiences it must name this client.
func (c *Client) person(id *oidc.IDToken) (Person, error) {
	var claims struct {
		Party    string `json:"azp"`
		Email    string `json:"email"`
		Verified any    `json:"email_verified"`
	}
	if err := id.Claims(&claims); err != nil {
		return Person{}, err
	}
	if claims.Party != c.config.ClientID && (claims.Party != "" || len(id.Audience) > 1) {
		return Person{}, errParty
	}
	// Only a true of JSON counts, not "true" or anything else.
	return Person{Subject: id.Subject, Email: claims.Email, Verified: claims.Verified == true}, nil
}

// provider asks for the addresses once it answers; a failure is not kept.
func (c *Client) provider(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	c.mu.Lock()
	found := c.found
	c.mu.Unlock()

	if found == nil {
		// The keys are fetched later with this context: not that of a request.
		var err error
		found, err = oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), c.http), c.config.Issuer)
		if err != nil {
			return nil, nil, fmt.Errorf("ask the provider: %w", err)
		}
		c.mu.Lock()
		c.found = found
		c.mu.Unlock()
	}

	return found, &oauth2.Config{ClientID: c.config.ClientID, ClientSecret: c.config.Secret, RedirectURL: c.config.Return,
		Endpoint: found.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email"}}, nil
}

// plain is an error of the token request without the answer's body, which may
// repeat what was sent, the secret too.
func plain(err error) error {
	var refused *oauth2.RetrieveError
	if !errors.As(err, &refused) || refused.Response == nil {
		return err
	}
	return fmt.Errorf("the provider refused the code: %s %q", refused.Response.Status, refused.ErrorCode)
}
