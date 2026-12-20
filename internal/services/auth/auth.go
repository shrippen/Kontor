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
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"kontor/internal/repos"
)

// minLength is the shortest password Kontor accepts.
const minLength = 10

// Lasting is how long a sign-in holds.
const Lasting = 30 * 24 * time.Hour

// wrongWait slows down guessing: each wrong password costs a second.
const wrongWait = time.Second

// tokenBytes is the length of a sign-in token: 256 bits.
const tokenBytes = 32

var (
	// errShort means a new password is shorter than minLength.
	errShort = fmt.Errorf("the password needs at least %d characters", minLength)
	// ErrWrong means the password does not fit.
	ErrWrong = errors.New("wrong password")
	// ErrBusy means another sign-in is being checked; try again shortly.
	ErrBusy = errors.New("another sign-in is being checked")
	// ErrNoPassword means none is set; kontor password sets one.
	ErrNoPassword = errors.New("no password set; run kontor password")
)

// Service checks passwords and sign-ins.
type Service struct {
	repo *repos.Auth
	turn sync.Mutex // one guess at a time, so each wrong one costs its wait
	wait time.Duration
	now  func() time.Time
}

// New returns the service.
func New(repo *repos.Auth) *Service {
	return &Service{repo: repo, wait: wrongWait, now: time.Now}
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

	// One guess at a time: one sent while another is checked or waits
	// is turned away at once, so no queue grows and only one bcrypt runs.
	if !s.turn.TryLock() {
		return "", ErrBusy
	}
	defer s.turn.Unlock()
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		time.Sleep(s.wait)
		return "", ErrWrong
	}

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
