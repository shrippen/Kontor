package fetch_test

import (
	"log/slog"
	"os"
	"strings"
	"testing"

	"kontor/internal/drivers/plugin"
	"kontor/internal/services/fetch"
)

func TestMain(m *testing.M) {
	plugin.Confine()
	os.Exit(m.Run())
}

// The log says at the start that plugins are not shut in, here because the
// settings lie where every plugin may read.
func TestExposedLogged(t *testing.T) {
	var log logs
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := newRig(t, "one")
	r.keep = []string{"/etc/kontor"}
	r.start("", fetch.Fetching)
	r.stop()
	r.stop = func() {}

	if count := strings.Count(log.String(), "plugins are not fully walled in"); count != 1 {
		t.Errorf("warned %d times: %s", count, log.String())
	}
}
