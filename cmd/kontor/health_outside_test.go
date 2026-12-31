package main

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Navidrome with an address but without user or password is shown on health
// as set wrong, and the page names what is lacking.
func TestNavidromeLoginOnHealth(t *testing.T) {
	for _, unset := range []string{navidromeUserEnv, navidromePasswordEnv} {
		t.Run(unset, func(t *testing.T) {
			withNavidrome(t, testkit.Folders(t), false, nil)
			t.Setenv(unset, "")
			a := opened(t)
			if !slices.Contains(a.outside.names(), model.ServiceNavidrome) || !slices.Contains(a.outside.misset, model.ServiceNavidrome) {
				t.Errorf("shown %q, set wrong %q", a.outside.names(), a.outside.misset)
			}
		})
	}
	for _, lang := range []string{"de", "en"} {
		said := i18n.T(i18n.Lang(lang), "health.misset.navidrome")
		if !strings.Contains(said, navidromeUserEnv) || !strings.Contains(said, navidromePasswordEnv) {
			t.Errorf("%s: %q", lang, said)
		}
	}
}

// A key Last.fm refuses is heard as such, not as its status alone.
func TestRefusedKeyOnHealth(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"invalid":   {http.StatusForbidden, `{"error":10,"message":"Invalid API key"}`},
		"suspended": {http.StatusOK, `{"error":26,"message":"Suspended API key"}`},
	} {
		t.Run(name, func(t *testing.T) {
			var heard notes
			ears.Store(&ear{to: &heard, hosts: hostsOf(&app{outside: &outsideServices{}})})
			defer ears.Store(nil)
			plain := http.DefaultTransport
			defer func() { http.DefaultTransport = plain }()
			http.DefaultTransport = overheard{answering(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: c.status, Body: io.NopCloser(strings.NewReader(c.body))}, nil
			})}

			t.Setenv(lastfmKeyEnv, "s3cretkey")
			newLastfm().Artist(context.Background(), "a")
			if len(heard) == 0 || heard[len(heard)-1] != "lastfm key" {
				t.Errorf("heard %q", heard)
			}
		})
	}
}
