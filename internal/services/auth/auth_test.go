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

// owner is the address the owner signs in from.
const owner = "192.0.2.1"

func TestSignIn(t *testing.T) {
	s := newService(t)
	if _, err := s.SignIn(owner, "anything at all"); !errors.Is(err, ErrNoPassword) {
		t.Errorf("no password: %v", err)
	}
	if err := s.SetPassword("short"); !errors.Is(err, errShort) {
		t.Errorf("short: %v", err)
	}
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(owner, "fog on the Elbe"); !errors.Is(err, ErrWrong) {
		t.Errorf("wrong: %v", err)
	}

	token, err := s.SignIn(owner, "fog on the elbe")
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
	errs := make(chan error, guesses)
	for range guesses {
		go func() {
			_, err := s.SignIn(owner, "not the password")
			errs <- err
		}()
	}
	busy, wrong := 0, 0
	for range guesses {
		switch err := <-errs; {
		case errors.Is(err, ErrBusy):
			busy++
		case errors.Is(err, ErrWrong):
			wrong++
		}
	}
	if busy != guesses-1 || wrong != 1 {
		t.Errorf("%d busy, %d wrong of %d", busy, wrong, guesses)
	}
}

// Someone guessing without pause from elsewhere does not keep the owner out.
func TestOwnerAmidGuesses(t *testing.T) {
	s := newService(t)
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	defer close(stop)
	for range 2 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
					s.SignIn("203.0.113.9", "not the password")
				}
			}
		}()
	}
	time.Sleep(100 * time.Millisecond) // the guesses are under way

	for try := range 5 {
		if _, err := s.SignIn(owner, "fog on the elbe"); err == nil {
			return
		} else if !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
		t.Logf("try %d busy", try)
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the owner stays out while someone guesses")
}
