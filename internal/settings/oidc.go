package settings

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// oidcReturn is where the provider sends the browser back to, below OIDC.URL.
const oidcReturn = "/anmelden/oidc/zurueck"

var (
	errOIDCWhole  = fault(faultOIDC, errors.New("oidc: needs issuer, client_id and url together"), "oidc.issuer", "oidc.client_id", "oidc.url")
	errOIDCIssuer = fault(faultIssuer, errors.New("oidc: issuer: need an https address, such as https://auth.example.org"), "oidc.issuer")
	errOIDCURL    = fault(faultURL, errors.New("oidc: url: need the address of Kontor without path, such as https://kontor.example.org"), "oidc.url")
)

// OIDC is the sign-in at an OpenID Connect provider (A-08). Its client secret
// comes from KONTOR_OIDC_SECRET, never from this file.
type OIDC struct {
	Issuer   string `yaml:"issuer"`
	ClientID string `yaml:"client_id"`
	// URL is where the browser reaches Kontor. The way back is built from it,
	// never from what a request claims.
	URL string `yaml:"url"`
	// Allowed are who may sign in, each by its "sub" or its verified e-mail;
	// none by default.
	Allowed []string `yaml:"allowed"`
}

// On says whether a provider is named.
func (o OIDC) On() bool { return o.Issuer != "" }

// Return is the address the provider sends back to.
func (o OIDC) Return() string { return strings.TrimSuffix(o.URL, "/") + oidcReturn }

func (o OIDC) check() error {
	if o.Issuer == "" && o.ClientID == "" && o.URL == "" && len(o.Allowed) == 0 {
		return nil
	}
	if o.Issuer == "" || o.ClientID == "" || o.URL == "" {
		return errOIDCWhole
	}

	// Without https, who sits between could send keys of its own. On the same
	// machine nobody does.
	issuer, ok := webAddressOf(o.Issuer)
	if !ok || (issuer.Scheme != "https" && !loopback(issuer.Hostname())) {
		return errOIDCIssuer
	}
	own, ok := webAddressOf(o.URL)
	if !ok || strings.TrimSuffix(own.Path, "/") != "" {
		return errOIDCURL
	}
	return nil
}

// webAddressOf reads an http or https address without user, query or fragment.
func webAddressOf(text string) (*url.URL, bool) {
	found, err := url.Parse(text)
	if err != nil || (found.Scheme != "http" && found.Scheme != "https") || found.Host == "" || found.User != nil || strings.ContainsAny(text, "?#") {
		return nil, false
	}
	return found, true
}

func loopback(host string) bool {
	addr, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && addr.IsLoopback()
}
