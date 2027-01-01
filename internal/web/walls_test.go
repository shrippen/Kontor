package web_test

import (
	"os"
	"strings"
	"testing"

	"kontor/internal/drivers/plugin"
	"kontor/internal/repos"
	"kontor/internal/services/fetch"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

func TestMain(m *testing.M) {
	plugin.Confine()
	os.Exit(m.Run())
}

// The page of the plugins says when they are not shut in, here because the
// settings lie where every plugin may read.
func TestExposedPlugins(t *testing.T) {
	const warning = "Kontor kann Plugins hier nicht ganz abschotten"
	for _, c := range []struct {
		keep string
		warn bool
	}{{"/etc/kontor", true}, {t.TempDir(), false}} {
		if !c.warn && plugin.CheckWalls() != nil {
			continue // this kernel warns whatever lies where
		}
		d := testkit.Database(t)
		keep(t, supplies, d, fetch.New(fetch.Parts{Downloads: repos.NewDownloads(d), Plugins: repos.NewPlugins(d), Albums: repos.NewAlbums(d),
			Matches: repos.NewMatches(d), Dir: t.TempDir(), Staging: t.TempDir(), Mode: fetch.ReadOnly, Keep: []string{c.keep}}))
		server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))

		if body := shows(t, server, "Woher sie kommen"); strings.Contains(body, warning) != c.warn {
			t.Errorf("%s: warned %v", c.keep, !c.warn)
		}
	}
}
