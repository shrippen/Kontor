package main

import (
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
