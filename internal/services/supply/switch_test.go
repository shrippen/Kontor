package supply_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/forge"
	"kontor/internal/services/supply"
)

// held has the next answer to an address that ends so wait until the returned
// function is called; asked is closed once it was asked for.
func (s *server) held(end string) (asked chan struct{}, release func()) {
	asked, goOn := make(chan struct{}), make(chan struct{})
	done := false
	s.before = func(r *http.Request) {
		s.mu.Lock()
		mine := !done && strings.HasSuffix(r.URL.Path, end)
		done = done || mine
		s.mu.Unlock()
		if mine {
			close(asked)
			<-goOn
		}
	}
	return asked, func() { close(goOn) }
}

func (b *bench) switched(t *testing.T, to *server) {
	t.Helper()
	to.token = "NEW"
	if err := b.Save(supply.Source{Kind: forge.Gitea, Address: to.URL + "/me/plugins", How: supply.Token, Token: "NEW"}); err != nil {
		t.Fatal(err)
	}
}

// What the server before still answers counts no more, and the new one is
// asked at once.
func TestSwitchWhileLooking(t *testing.T) {
	b, other := newBench(t).named(t), newServer(t)
	b.server.release(t, "old", "1", "old", "1")
	other.release(t, "fresh", "1", "fresh", "1")
	asked, release := b.server.held("/releases")
	if err := b.AskNow(); err != nil {
		t.Fatal(err)
	}
	<-asked
	b.switched(t, other)
	if err := b.AskNow(); err != nil {
		t.Fatal(err)
	}
	release()
	for end := time.Now().Add(patience); b.view(t).Looking || b.view(t).Looked.IsZero(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the new one is not asked")
		}
	}
	time.Sleep(100 * time.Millisecond) // the old answer too
	if got := b.view(t).Offers; len(got) != 1 || got[0].Name != "fresh" {
		t.Errorf("%+v", got)
	}
}

// The access to a new server never goes to the one before.
func TestSwitchWhileLoading(t *testing.T) {
	b, other := newBench(t).named(t), newServer(t)
	b.server.release(t, "one", "1", "one", "1")
	if err := b.Look(context.Background()); err != nil {
		t.Fatal(err)
	}
	asked, release := b.server.held(".sha256")
	if err := b.Install("one"); err != nil {
		t.Fatal(err)
	}
	<-asked
	b.switched(t, other)
	release()
	if job := b.ended(t); job.State != supply.Failed {
		t.Errorf("%+v", job)
	}
	b.server.mu.Lock()
	defer b.server.mu.Unlock()
	if slices.Contains(b.server.seen, "Bearer NEW") {
		t.Errorf("the old server saw %q", b.server.seen)
	}
}
