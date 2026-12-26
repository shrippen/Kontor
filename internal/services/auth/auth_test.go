package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// here and there are two senders.
var (
	here  = Sender{Name: "198.51.100.4"}
	there = Sender{Name: "203.0.113.7"}
)

func newService(t *testing.T) *Service {
	t.Helper()
	d := testkit.Database(t)
	return New(repos.NewAuth(d))
}

func TestSignIn(t *testing.T) {
	s := newService(t)
	if _, err := s.SignIn(here, "anything at all"); !errors.Is(err, ErrNoPassword) {
		t.Errorf("no password: %v", err)
	}
	if err := s.SetPassword("short"); !errors.Is(err, errShort) {
		t.Errorf("short: %v", err)
	}
	if err := s.SetPassword("fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(here, "fog on the Elbe"); !errors.Is(err, ErrWrong) {
		t.Errorf("wrong: %v", err)
	}

	token, err := s.SignIn(here, "fog on the elbe")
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
	s, start := withPassword(t)

	for i := range failLimit {
		if _, err := s.SignIn(here, "not the password"); !errors.Is(err, ErrWrong) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err := s.SignIn(here, "fog on the elbe"); !errors.Is(err, ErrThrottled) {
		t.Errorf("right password while throttled: %v", err)
	}

	s.now = func() time.Time { return start.Add(failWindow) }
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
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
		s.SignIn(here, "not the password")
	}
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	for i := range failLimit {
		if _, err := s.SignIn(here, "not the password"); !errors.Is(err, ErrWrong) {
			t.Fatalf("guess %d after a sign-in: %v", i, err)
		}
	}
}

// withPassword is a service whose clock stands still at the time it returns.
func withPassword(t *testing.T) (*Service, time.Time) {
	t.Helper()
	s := newService(t)

	// The least cost: these tests make a hundred guesses and more.
	hash, err := bcrypt.GenerateFromPassword([]byte("fog on the elbe"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.SetPassword(string(hash)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.now = func() time.Time { return start }
	return s, start
}

// guess makes n wrong guesses of one sender, all of which get checked.
func guess(t *testing.T, s *Service, from Sender, n int) {
	t.Helper()
	for i := range n {
		if _, err := s.SignIn(from, "not the password"); !errors.Is(err, ErrWrong) {
			t.Fatalf("guess %d of %v: %v", i, from, err)
		}
	}
}

// numbered is one of many senders.
func numbered(kind string, i int) Sender { return Sender{Name: fmt.Sprintf("%s %d", kind, i)} }

// spread makes n wrong guesses, failLimit from each of as many senders.
func spread(t *testing.T, s *Service, n int) {
	t.Helper()
	for i := range n {
		guess(t, s, numbered("sender", i/failLimit), 1)
	}
}

// A sender over the limit is turned away alone, and a sign-in of another
// leaves that so.
func TestThrottleBySender(t *testing.T) {
	s, _ := withPassword(t)
	guess(t, s, there, failLimit)
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Errorf("another sender: %v", err)
	}
	if _, err := s.SignIn(there, "fog on the elbe"); !errors.Is(err, ErrThrottled) {
		t.Errorf("after the sign-in of another: %v", err)
	}
}

// A group gets groupLimit guesses from all its senders together; a sign-in of
// one takes only its own out, and another group is not touched.
func TestThrottleGroup(t *testing.T) {
	s, _ := withPassword(t)
	in := func(group string, i int) Sender { return Sender{Name: fmt.Sprintf("%s %d", group, i), Group: group} }
	for i := range groupLimit - 1 {
		guess(t, s, in("a", i), 1)
	}
	if _, err := s.SignIn(in("a", 0), "fog on the elbe"); err != nil {
		t.Fatalf("below the limit: %v", err)
	}

	// One is out again, so two more fit.
	guess(t, s, in("a", groupLimit), 1)
	guess(t, s, in("a", groupLimit+1), 1)
	if _, err := s.SignIn(in("a", 0), "fog on the elbe"); !errors.Is(err, ErrThrottled) {
		t.Errorf("at the limit: %v", err)
	}
	if _, err := s.SignIn(in("b", 0), "fog on the elbe"); err != nil {
		t.Errorf("another group: %v", err)
	}
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Errorf("no group: %v", err)
	}
}

// No more than checksAtOnce passwords are hashed at once: a further one waits.
func TestChecksAtOnce(t *testing.T) {
	const wait = 200 * time.Millisecond
	s, _ := withPassword(t)
	for range 4 {
		s.slots <- struct{}{}
	}

	done := make(chan error, 1)
	go func() {
		_, err := s.SignIn(here, "fog on the elbe")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("checked beside four others: %v", err)
	case <-time.After(wait):
	}

	<-s.slots
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// Over totalLimit everyone is turned away, until the window has passed; the
// service never keeps more failures than that.
func TestThrottleTogether(t *testing.T) {
	s, start := withPassword(t)
	spread(t, s, totalLimit)
	for i := range totalLimit {
		if _, err := s.SignIn(numbered("new", i), "not the password"); !errors.Is(err, ErrThrottled) {
			t.Fatalf("new sender %d: %v", i, err)
		}
	}
	if _, err := s.SignIn(here, "fog on the elbe"); !errors.Is(err, ErrThrottled) {
		t.Errorf("right password over the total: %v", err)
	}
	if len(s.fails) != totalLimit {
		t.Errorf("%d failures kept, want %d", len(s.fails), totalLimit)
	}

	s.now = func() time.Time { return start.Add(failWindow) }
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Errorf("after the window: %v", err)
	}
	if len(s.fails) != 0 {
		t.Errorf("%d expired failures kept", len(s.fails))
	}
}

// A sign-in takes the failures of its sender out of the total, no others.
func TestSignInClearsTotal(t *testing.T) {
	s, _ := withPassword(t)
	guess(t, s, here, failLimit-1)
	spread(t, s, totalLimit-failLimit)
	if _, err := s.SignIn(here, "fog on the elbe"); err != nil {
		t.Fatal(err)
	}
	if want := totalLimit - failLimit; len(s.fails) != want {
		t.Errorf("%d failures kept, want %d", len(s.fails), want)
	}
}

// Senders guessing at once cannot pass the total either.
func TestSendersAtOnce(t *testing.T) {
	s, _ := withPassword(t)
	spread(t, s, totalLimit-failLimit)

	const senders = 3 * failLimit
	errs := make(chan error, senders)
	for i := range senders {
		go func() {
			_, err := s.SignIn(numbered("new", i), "not the password")
			errs <- err
		}()
	}
	wrong := 0
	for range senders {
		switch err := <-errs; {
		case errors.Is(err, ErrWrong):
			wrong++
		case !errors.Is(err, ErrThrottled):
			t.Errorf("guess: %v", err)
		}
	}
	if wrong != failLimit {
		t.Errorf("%d of %d guesses checked, want %d", wrong, senders, failLimit)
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
			_, err := s.SignIn(here, "not the password")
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
