// Package auth signs the owner in with a password (A-08). The password is
// kept only as a bcrypt hash; a sign-in is a random token in a cookie, of
// which the database keeps only the SHA-256.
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
// sign-ins is turned away until the window has passed. totalLimit does the
// same for all senders together, as one who guesses may have many addresses:
// he gets at most 100 guesses in a quarter of an hour, and it takes 20
// senders to lock out the owner.
const (
	failLimit  = 5
	totalLimit = 100
	failWindow = 15 * time.Minute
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

	mu    sync.Mutex
	fails []failure     // wrong passwords, and guesses being checked
	slots chan struct{} // bcrypt checks running, at most checksAtOnce
}

// failure is one wrong password of a sender.
type failure struct {
	from string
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
// names the sender; wrong passwords are counted under it.
func (s *Service) SignIn(from, password string) (string, error) {
	hash, err := s.repo.Password()
	if err != nil {
		return "", err
	}
	if hash == "" {
		return "", ErrNoPassword
	}

	if !s.book(from) {
		return "", ErrThrottled
	}
	if !s.check(hash, password) {
		return "", ErrWrong
	}
	s.clear(from)

	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	now := s.now()
	if err := s.repo.DropBefore(now.Add(-Lasting)); err != nil {
		return "", err
	}
	return token, s.repo.AddSession(digest(token), now)
}

// book counts a guess as wrong before it is checked, so a burst cannot pass
// a limit before the first failure counts; false when one is reached. A guess
// turned away is not kept, so there are never more than totalLimit.
func (s *Service) book(from string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.fails = slices.DeleteFunc(s.fails, func(f failure) bool { return now.Sub(f.at) >= failWindow })

	own := 0
	for _, f := range s.fails {
		if f.from == from {
			own++
		}
	}
	if own >= failLimit || len(s.fails) >= totalLimit {
		return false
	}
	s.fails = append(s.fails, failure{from, now})
	return true
}

// clear forgets the failures of a sender once it is in.
func (s *Service) clear(from string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails = slices.DeleteFunc(s.fails, func(f failure) bool { return f.from == from })
}

func (s *Service) check(hash, password string) bool {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// SignedIn tells whether a token belongs to a sign-in that still holds.
func (s *Service) SignedIn(token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	created, ok, err := s.repo.Session(digest(token))
	if err != nil || !ok {
		return false, err
	}
	return s.now().Sub(created) < Lasting, nil
}

// SignOut ends a sign-in.
func (s *Service) SignOut(token string) error { return s.repo.DropSession(digest(token)) }

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
