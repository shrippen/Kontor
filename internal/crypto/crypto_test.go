package crypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const (
	strong = "q8Zt3vXbN1mKc7RyLw5Hs0UeJf2GdPaT+oi="
	other  = "w5Hs0UeJf2GdPaT+oi=q8Zt3vXbN1mKc7RyL"
)

func box(t *testing.T, secret string) *sealer {
	t.Helper()
	b, err := newSealer(secret)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSealOpen(t *testing.T) {
	b := box(t, strong)
	sealed := b.Seal("plugin/example", "session")
	if bytes.Contains(sealed, []byte("session")) {
		t.Error("the text is readable")
	}
	if bytes.Equal(sealed, b.Seal("plugin/example", "session")) {
		t.Error("the same text looks the same twice")
	}
	if got, err := box(t, strong).Open("plugin/example", sealed); err != nil || got != "session" {
		t.Errorf("%q %v", got, err)
	}
}

func TestOpenRefused(t *testing.T) {
	b := box(t, strong)
	sealed := b.Seal("plugin/example", "session")
	altered := bytes.Clone(sealed)
	altered[len(altered)-1] ^= 1

	for name, open := range map[string]func() (string, error){
		"other name": func() (string, error) { return b.Open("plugin/other", sealed) },
		"other key":  func() (string, error) { return box(t, other).Open("plugin/example", sealed) },
		"altered":    func() (string, error) { return b.Open("plugin/example", altered) },
		"cut":        func() (string, error) { return b.Open("plugin/example", sealed[:5]) },
		"empty":      func() (string, error) { return b.Open("plugin/example", nil) },
	} {
		if got, err := open(); !errors.Is(err, ErrOpen) || got != "" {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestWeakKey(t *testing.T) {
	for _, secret := range []string{"", "password", strings.Repeat("ab", 40), strong[:31]} {
		if _, err := newSealer(secret); !errors.Is(err, errWeak) || (secret != "" && strings.Contains(err.Error(), secret)) {
			t.Errorf("%q: %v", secret, err)
		}
	}
}
