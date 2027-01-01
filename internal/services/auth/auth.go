// Package auth signs the owner in with a password or at an OpenID Connect
// provider (A-08), and holds the tokens of the HTTP API (A-13). The password is kept only as a bcrypt hash; a sign-in is a
// random token in a cookie, of which the database keeps only the SHA-256.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"kontor/internal/repos"
)

// minLength is the shortest password Kontor accepts.
const minLength = 10

// Lasting is how long a sign-in holds.
const Lasting = 30 * 24 * time.Hour

// After failLimit wrong passwords of one sender within failWindow each of its
// sign-ins is turned away until the window has passed. groupLimit does the
// same for the senders of a group, as one line gets an IPv6 /56 to /48 and so
// up to 65536 senders of its own. totalLimit does it for everyone, as one who
// guesses may have many lines: at most 100 guesses in a quarter of an hour.
//
// What remains: who guesses from 20 IPv4 addresses or 5 IPv6 /48 (or a mix)
// each quarter of an hour still locks out everyone, and one /48 locks out
// those in it. A restart lifts it.
const (
	failLimit  = 5
	groupLimit = 20
	totalLimit = 100
	failWindow = 15 * time.Minute
)

// The same brake, each with a count of its own, holds back who begins one
// sign-in at the provider after the other or shows wrong tokens of the API. It
// has no totalLimit, so nobody is locked out by others; instead the oldest
// entry goes when brakeKeep is reached.
const (
	noTotal   = 0
	brakeKeep = 10000
)

// checksAtOnce bounds the bcrypt checks running together; more wait.
const checksAtOnce = 4

// tokenBytes is the length of a sign-in token: 256 bits.
const tokenBytes = 32

var (
	// errShort means a new password is shorter than minLength.
	errShort = fmt.Errorf("the password needs at least %d characters", minLength)
	// ErrWrong means the password does not fit.
	ErrWrong = errors.New("wrong password")
	// ErrThrottled means too many wrong passwords lately; try again later.
	ErrThrottled = errors.New("too many wrong passwords; try again later")
	// ErrNoPassword means none is set; kontor password sets one.
	ErrNoPassword = errors.New("no password set; run kontor password")
)

// Service checks passwords and sign-ins.
type Service struct {
	repo *repos.Auth
	now  func() time.Time

	brake                // wrong passwords, and guesses being checked
	begins brake         // sign-ins begun at the provider and not finished
	tokens brake         // wrong tokens of the API
	slots  chan struct{} // bcrypt checks running, at most checksAtOnce

	oidc openID // the sign-in at a provider; see oidc.go
}

// Sender is who signs in, as wrong passwords are counted: Name is its own,
// Group one it shares with its neighbours, "" for none.
type Sender struct{ Name, Group string }

// brake counts what senders did wrong within failWindow.
type brake struct {
	mu    sync.Mutex
	fails []failure
}

// failure is one entry of a sender.
type failure struct {
	from Sender
	at   time.Time
}

// New returns the service.
func New(repo *repos.Auth) *Service {
	return &Service{repo: repo, now: time.Now, slots: make(chan struct{}, checksAtOnce)}
}

// SetPassword replaces the password and signs everyone out.
func (s *Service) SetPassword(password string) error {
	if len([]rune(password)) < minLength {
		return errShort
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.repo.SetPassword(string(hash))
}

// HasPassword tells whether a password is set.
func (s *Service) HasPassword() (bool, error) {
	hash, err := s.repo.Password()
	return hash != "", err
}

// SignIn checks the password and returns a new token for the cookie. from
// is the sender; wrong passwords are counted for it.
func (s *Service) SignIn(from Sender, password string) (string, error) {
	if err := s.Confirm(from, password); err != nil {
		return "", err
	}
	return s.newSession(byPassword)
}

// Confirm checks the password alone, as before a change that weighs much.
// Wrong ones count as at the sign-in.
func (s *Service) Confirm(from Sender, password string) error {
	hash, err := s.repo.Password()
	if err != nil {
		return err
	}
	if hash == "" {
		return ErrNoPassword
	}

	if !s.book(from, s.now(), totalLimit) {
		return ErrThrottled
	}
	if !s.check(hash, password) {
		return ErrWrong
	}
	s.clear(from.Name)
	return nil
}

// byPassword marks a sign-in that came with the password.
const byPassword = ""

// newSession signs in who has shown the password or came from the provider,
// and notes which as person.
func (s *Service) newSession(person string) (string, error) {
	token, err := randomHex()
	if err != nil {
		return "", err
	}
	now := s.now()
	if err := s.repo.DropBefore(now.Add(-Lasting)); err != nil {
		return "", err
	}
	return token, s.repo.AddSession(digest(token), person, now)
}

// book counts a guess as wrong before it is checked, so a burst cannot pass
// a limit before the first failure counts; false when one is reached. A guess
// turned away is not kept, so there are never more than total.
func (b *brake) book(from Sender, now time.Time, total int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fails = slices.DeleteFunc(b.fails, func(f failure) bool { return now.Sub(f.at) >= failWindow })

	own, group := 0, 0
	for _, f := range b.fails {
		if f.from.Name == from.Name {
			own++
		}
		if from.Group != "" && f.from.Group == from.Group {
			group++
		}
	}
	if own >= failLimit || group >= groupLimit || total != noTotal && len(b.fails) >= total {
		return false
	}
	if total == noTotal && len(b.fails) >= brakeKeep {
		b.fails = slices.Delete(b.fails, 0, 1)
	}
	b.fails = append(b.fails, failure{from, now})
	return true
}

// clear forgets the failures of a sender once it is in, not those of others
// in its group.
func (b *brake) clear(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fails = slices.DeleteFunc(b.fails, func(f failure) bool { return f.from.Name == name })
}

func (s *Service) check(hash, password string) bool {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// SignedIn tells whether a token belongs to a sign-in that still holds.
func (s *Service) SignedIn(token string) (bool, error) {
	_, holds, err := s.holder(token)
	return holds, err
}

// holder is who the sign-in of a token came from, and whether it still holds.
func (s *Service) holder(token string) (person string, holds bool, err error) {
	if token == "" {
		return "", false, nil
	}
	created, person, ok, err := s.repo.Session(digest(token))
	if err != nil || !ok {
		return "", false, err
	}
	return person, s.now().Sub(created) < Lasting && s.stillAllowed(person), nil
}

// SignOut ends a sign-in.
func (s *Service) SignOut(token string) error { return s.repo.DropSession(digest(token)) }

// randomHex is a new secret of tokenBytes.
func randomHex() (string, error) {
	raw := make([]byte, tokenBytes)
	_, err := rand.Read(raw)
	return hex.EncodeToString(raw), err
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
