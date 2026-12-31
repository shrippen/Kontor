package main

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// openedForConcerts is the program with a place for concerts, or none, and a
// Ticketmaster key, or none.
func openedForConcerts(t *testing.T, place, key string) *app {
	t.Helper()
	config(t, testkit.Folders(t), false)
	t.Setenv(ticketmasterKeyEnv, key)
	path := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	if err := os.WriteFile(path, append(readFile(t, path), "\n"+place...), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

const somewhere = "concerts: {latitude: 10, longitude: 10}\n"

func TestConcertsWired(t *testing.T) {
	for name, c := range map[string]struct {
		place, key  string
		on, tickets bool
	}{
		"off":        {"", "key", false, false},
		"no key":     {somewhere, "", true, false},
		"with a key": {somewhere, "key", true, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := openedForConcerts(t, c.place, c.key)
			if a.concerts.On() != c.on || !private(a.concerts, "parts", "Tickets").IsNil() != c.tickets {
				t.Error("on", a.concerts.On())
			}
			used := slices.Contains(a.outside.names(), model.ServiceTicketmaster)
			heard, ok := (&ear{hosts: hostsOf(a)}).name(&url.URL{Host: "app.ticketmaster.com"})
			if used != c.tickets || !ok || heard != model.ServiceTicketmaster {
				t.Error("on health:", used, heard)
			}
			if !slices.ContainsFunc(a.queueTable(), func(r queueRow) bool { return r.queue == a.concertAsks && r.served == servedAlways }) {
				t.Error("its queue is not served")
			}
			if err := a.concerts.Ask(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
