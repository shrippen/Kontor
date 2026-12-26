package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"kontor/internal/drivers/oidc"
)

// AttemptLasting is how long a sign-in at the provider may take.
const AttemptLasting = 10 * time.Minute

// attemptLimit is how many sign-ins under way are kept, as anyone may begin
// one; the oldest goes first.
const attemptLimit = 1000

var (
	// ErrNoProvider means kontor.yaml names none.
	ErrNoProvider = errors.New("no OpenID Connect provider is set")
	// ErrAttempt means the way back fits no sign-in this browser began: too
	// old, used already, or another state.
	ErrAttempt = errors.New("this sign-in was not begun here, or is too old")
	// ErrNotAllowed means the person is not in oidc.allowed.
	ErrNotAllowed = errors.New("this person may not sign in")
	// ErrProvider means the provider is away or what it sent does not hold.
	ErrProvider = errors.New("the sign-in at the provider failed")
)

// Door says what the sign-in page offers of a provider.
type Door int

const (
	DoorNone   Door = iota // none is set
	DoorOpen               // the allowed ones may come
	DoorNobody             // a provider, but nobody is allowed
)

// openID is the sign-in at a provider and the attempts under way, each by the
// cookie of the browser that began it:
//
//	BeginOIDC ─► cookie ─► attempts[cookie] ─► FinishOIDC, once
type openID struct {
	client  *oidc.Client // nil: none
	allowed []string

	mu       sync.Mutex
	attempts map[string]attempt
}

type attempt struct {
	oidc.Attempt
	until time.Time
}

// UseProvider offers the sign-in at a provider to those in allowed, by "sub"
// or verified e-mail.
func (s *Service) UseProvider(client *oidc.Client, allowed []string) {
	s.oidc.client, s.oidc.allowed = client, allowed
	s.oidc.attempts = map[string]attempt{}
}

// Provider is what the sign-in page offers, and the provider's name.
func (s *Service) Provider() (string, Door) {
	if s.oidc.client == nil {
		return "", DoorNone
	}
	if len(s.oidc.allowed) == 0 {
		return s.oidc.client.Name(), DoorNobody
	}
	return s.oidc.client.Name(), DoorOpen
}

// BeginOIDC returns where the browser goes, and the value of its cookie.
func (s *Service) BeginOIDC(ctx context.Context) (address, cookie string, err error) {
	if _, door := s.Provider(); door != DoorOpen {
		return "", "", ErrNoProvider
	}
	a := attempt{oidc.NewAttempt(), s.now().Add(AttemptLasting)}
	if address, err = s.oidc.client.Address(ctx, a.Attempt); err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrProvider, err)
	}
	cookie = rand.Text()
	s.keep(cookie, a)
	return address, cookie, nil
}

// MayBegin counts a sign-in this sender begins at the provider; false when
// it began too many without finishing one.
func (s *Service) MayBegin(from Sender) bool { return s.begins.book(from, s.now(), noTotal) }

// Arrived forgets what this sender began, once it is in.
func (s *Service) Arrived(from Sender) { s.begins.clear(from.Name) }

// keep stores an attempt, dropping the old ones and, when full, the oldest.
func (s *Service) keep(cookie string, a attempt) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()

	now := s.now()
	oldest := ""
	for key, held := range s.oidc.attempts {
		if !now.Before(held.until) {
			delete(s.oidc.attempts, key)
			continue
		}
		if oldest == "" || held.until.Before(s.oidc.attempts[oldest].until) {
			oldest = key
		}
	}
	if len(s.oidc.attempts) >= attemptLimit {
		delete(s.oidc.attempts, oldest)
	}
	s.oidc.attempts[cookie] = a
}

// take gives an attempt out, only once.
func (s *Service) take(cookie string) (attempt, bool) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()

	a, ok := s.oidc.attempts[cookie]
	delete(s.oidc.attempts, cookie)
	return a, ok && s.now().Before(a.until)
}

// FinishOIDC checks what came back to the browser with this cookie and returns
// a new token of a sign-in, as SignIn does.
func (s *Service) FinishOIDC(ctx context.Context, cookie, state, code string) (string, error) {
	if s.oidc.client == nil {
		return "", ErrNoProvider
	}
	a, ok := s.take(cookie)
	if !ok || state != a.State {
		return "", ErrAttempt
	}
	person, err := s.oidc.client.Redeem(ctx, code, a.Attempt)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrProvider, err)
	}
	if !s.mayEnter(person) {
		// The owner finds here what to write into oidc.allowed.
		slog.Warn("sign-in refused: not in oidc.allowed", "sub", person.Subject, "email", person.Email, "verified", person.Verified)
		return "", ErrNotAllowed
	}
	return s.newSession(s.personOf(s.entryFor(person)))
}

// longestCode is how much of the provider's error code the log keeps.
const longestCode = 64

// DenyOIDC ends the sign-in with this cookie, for which the provider sent an
// error instead of a code: no token is asked for. The error it returns names
// the provider's code, for the log.
func (s *Service) DenyOIDC(cookie, state, code string) error {
	if s.oidc.client == nil {
		return ErrNoProvider
	}
	a, ok := s.take(cookie)
	if !ok || state != a.State {
		return ErrAttempt
	}
	return fmt.Errorf("%w: the provider said %q", ErrProvider, clean(code))
}

// clean cuts a text from outside short and drops what does not print.
func clean(text string) string {
	printed := []rune(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text))
	return string(printed[:min(len(printed), longestCode)])
}

// mayEnter says whether oidc.allowed names this person.
func (s *Service) mayEnter(p oidc.Person) bool { return s.entryFor(p) != "" }

// entryFor is the entry of oidc.allowed that names this person, or "". An
// e-mail counts only if the provider has verified it. An entry with an @ is
// never compared with the "sub": some providers send there an address that
// people set themselves.
func (s *Service) entryFor(p oidc.Person) string {
	i := slices.IndexFunc(s.oidc.allowed, func(one string) bool {
		if strings.Contains(one, "@") {
			return p.Verified && strings.EqualFold(one, p.Email)
		}

		return one == p.Subject
	})
	if i < 0 {
		return ""
	}
	return s.oidc.allowed[i]
}

// personOf is what a sign-in keeps of an entry: a "sub" means someone else at
// another issuer, so the issuer goes with it.
func (s *Service) personOf(entry string) string {
	return s.oidc.client.Issuer() + " " + entry
}

// stillAllowed says whether a sign-in of this person holds: the password's
// always, one from the provider while kontor.yaml names issuer and entry.
func (s *Service) stillAllowed(person string) bool {
	if person == byPassword {
		return true
	}
	if s.oidc.client == nil {
		return false
	}
	return slices.ContainsFunc(s.oidc.allowed, func(entry string) bool { return s.personOf(entry) == person })
}
