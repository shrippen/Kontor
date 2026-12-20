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
	return New(repos.NewAuth(d))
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

// After failLimit wrong passwords within failWindow every sign-in is turned
// away, the right password too, until the window has passed (as in Andon).
func TestThrottle(t *testing.T) {
	s := newService(t)
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.now = func() time.Time { return start }

	for i := range failLimit {
		if _, err := s.SignIn("not the password"); !errors.Is(err, ErrWrong) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err := s.SignIn("fog on the elbe"); !errors.Is(err, ErrThrottled) {
		t.Errorf("right password while throttled: %v", err)
	}

	s.now = func() time.Time { return start.Add(failWindow) }
	if _, err := s.SignIn("fog on the elbe"); err != nil {
		t.Errorf("after the window: %v", err)
	}
}

// A sign-in clears the failures before it.
func TestSignInClears(t *testing.T) {
	s := newService(t)
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	for range failLimit - 1 {
		s.SignIn("not the password")
	}
	if _, err := s.SignIn("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	for i := range failLimit {
		if _, err := s.SignIn("not the password"); !errors.Is(err, ErrWrong) {
			t.Fatalf("guess %d after a sign-in: %v", i, err)
		}
	}
}

// Guesses sent at once are booked before they are checked, so a burst
// cannot pass the limit before the first failure counts.
func TestGuessesAtOnce(t *testing.T) {
	s := newService(t)
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}

	const guesses = 3 * failLimit
	errs := make(chan error, guesses)
	for range guesses {
		go func() {
			_, err := s.SignIn("not the password")
			errs <- err
		}()
	}
	wrong := 0
	for range guesses {
		switch err := <-errs; {
		case errors.Is(err, ErrWrong):
			wrong++
		case !errors.Is(err, ErrThrottled):
			t.Errorf("guess: %v", err)
		}
	}
	if wrong != failLimit {
		t.Errorf("%d of %d guesses checked, want %d", wrong, guesses, failLimit)
	}
}
