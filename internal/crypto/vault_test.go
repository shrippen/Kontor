package crypto

import (
	"encoding/base64"
	"errors"
	"testing"
)

// What installations stored before the vault was made still opens.
func TestVaultOpensStored(t *testing.T) {
	for _, c := range []struct {
		area               Area
		name, sealed, want string
	}{
		{Plugins, "one", "HEhBDLTukaqxd2inT6dKw4PHXpy7zh7HBqjC8ywzaF9ZM6N6EzXeUMH3lDUuMA==", "text of plugin/one"},
		{Supply, "plugin-source", "2Mf1c/C26rNLrrlxA+vjt/Euf5twLyg13pEYwDUMdhe6Q2fdEePHePHQkzCk4a5EvAx7COJ1tD0=", "text of supply/plugin-source"},
		{Keys, "KONTOR_LASTFM_KEY", "HM3J63NnEUapzGUPK6wj6plLw1GcYL820UpYregIiUebilIlnDV8Ol0gAtH1dsE37fxORncvpnjx7qyBIw==", "text of service/KONTOR_LASTFM_KEY"},
	} {
		sealed, err := base64.StdEncoding.DecodeString(c.sealed)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := NewVault(c.area, strong).Open(c.name, sealed); err != nil || got != c.want {
			t.Errorf("%s: %q %v", c.area, got, err)
		}
	}
}

// A secret opens in its own area alone, and only with its key.
func TestVaultRefuses(t *testing.T) {
	sealed, err := NewVault(Plugins, strong).Seal("one", "session")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []Vault{NewVault(Supply, strong), NewVault(Plugins, other)} {
		if got, err := v.Open("one", sealed); !errors.Is(err, ErrOpen) || got != "" {
			t.Errorf("%q %v", got, err)
		}
	}
}

func TestVaultWithoutKey(t *testing.T) {
	for secret, want := range map[string]State{"": KeyMissing, "password": KeyWeak} {
		v := NewVault(Keys, secret)
		_, sealing := v.Seal("one", "x")
		_, opening := v.Open("one", []byte("x"))
		if v.State() != want || !v.State().Locks() || !errors.Is(sealing, ErrNoKey) || !errors.Is(opening, ErrNoKey) {
			t.Errorf("%q: %s %v %v", secret, v.State(), sealing, opening)
		}
	}
	if state := NewVault(Keys, strong).State(); state != KeyOK || state.Locks() {
		t.Error(state)
	}
}
