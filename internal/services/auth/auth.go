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

// After failLimit wrong passwords within failWindow every sign-in is turned
// away until the window has passed, as in Andon for one account.
const (
	failLimit  = 5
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
	fails []time.Time   // wrong passwords, and guesses being checked
	slots chan struct{} // bcrypt checks running, at most checksAtOnce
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

// SignIn checks the password and returns a new token for the cookie.
func (s *Service) SignIn(password string) (string, error) {
	hash, err := s.repo.Password()
	if err != nil {
		return "", err
	}
	if hash == "" {
		return "", ErrNoPassword
	}

	if !s.book() {
		return "", ErrThrottled
	}
	if !s.check(hash, password) {
		return "", ErrWrong
	}
	s.clear()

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
// the limit before the first failure counts; false when the limit is reached.
func (s *Service) book() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.fails = slices.DeleteFunc(s.fails, func(at time.Time) bool { return now.Sub(at) >= failWindow })
	if len(s.fails) >= failLimit {
		return false
	}
	s.fails = append(s.fails, now)
	return true
}

// clear forgets the failures once the owner is in.
func (s *Service) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails = nil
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
