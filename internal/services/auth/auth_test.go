package auth

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/repos"
)

func newService(t *testing.T) *Service {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := New(repos.NewAuth(d))
	s.wait = 0
	return s
}

func TestSignIn(t *testing.T) {
	s := newService(t)
	if _, err := s.SignIn("anything at all"); !errors.Is(err, ErrNoPassword) {
		t.Errorf("no password: %v", err)
	}
	if err := s.SetPassword("short"); !errors.Is(err, errShort) {
		t.Errorf("short: %v", err)
	}
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn("fog on the Elbe"); !errors.Is(err, ErrWrong) {
		t.Errorf("wrong: %v", err)
	}

	token, err := s.SignIn("fog on the elbe")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SignedIn(token); !ok || err != nil {
		t.Errorf("signed in: %v %v", ok, err)
	}
	if ok, _ := s.SignedIn(token + "0"); ok {
		t.Error("another token counts")
	}

	// A sign-in ends after Lasting, and when the password changes.
	start := time.Now()
	s.now = func() time.Time { return start.Add(Lasting + time.Minute) }
	if ok, _ := s.SignedIn(token); ok {
		t.Error("old sign-in still holds")
	}
	s.now = time.Now
	if err := s.SetPassword("a new password"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SignedIn(token); ok {
		t.Error("sign-in holds after a new password")
	}
}

// Guesses sent at once do not queue: one is checked, the others are
// turned away at once, and only the one checked costs its wait.
func TestGuessesAtOnce(t *testing.T) {
	s := newService(t)
	s.wait = 200 * time.Millisecond
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}

	const guesses = 4
	start := time.Now()
	errs := make(chan error, guesses)
	for range guesses {
		go func() {
			_, err := s.SignIn("not the password")
			errs <- err
		}()
	}
	busy := 0
	for range guesses {
		if errors.Is(<-errs, ErrBusy) {
			busy++
		}
	}
	if took := time.Since(start); busy == 0 || took > 2*s.wait {
		t.Errorf("%d of %d busy, took %v", busy, guesses, took)
	}
}
