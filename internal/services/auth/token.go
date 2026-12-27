package auth

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"kontor/internal/model"
)

// tokenPrefix tells a token of the API from other secrets.
const tokenPrefix = "kontor_"

// nameLimit is the longest name of a token.
const nameLimit = 80

var (
	// ErrTokenName means a token has no name, or one that is too long or
	// holds control characters.
	ErrTokenName = model.BadInput(fmt.Sprintf("the token needs a name of at most %d characters", nameLimit))
	// ErrTokenRight means a token may do something there is not.
	ErrTokenRight = model.BadInput("a token may read or write")
	// ErrNoToken means there is no token of this number.
	ErrNoToken = model.NotFound("no such token")
)

// NewToken makes a token of the HTTP API (A-13) and returns its secret, which
// is told this once: only its SHA-256 is kept.
func (s *Service) NewToken(name string, may model.TokenRight) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > nameLimit || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrTokenName
	}
	if may != model.TokenReads && may != model.TokenWrites {
		return "", ErrTokenRight
	}
	random, err := randomHex()
	if err != nil {
		return "", err
	}
	secret := tokenPrefix + random
	return secret, s.repo.AddToken(name, digest(secret), may, s.now())
}

// Tokens lists the tokens of the API.
func (s *Service) Tokens() ([]model.Token, error) { return s.repo.Tokens() }

// RevokeToken ends a token.
func (s *Service) RevokeToken(id int64) error {
	found, err := s.repo.DropToken(id)
	if err == nil && !found {
		return ErrNoToken
	}
	return err
}

// MayMiss counts a wrong token of this sender; false when it showed too many.
// The right one is never turned away, so no script locks out another behind
// the same address, and a token is too long to guess anyway.
func (s *Service) MayMiss(from Sender) bool { return s.tokens.book(from, s.now(), noTotal) }

// TokenMay says what the token of this secret may do; "" if none holds.
func (s *Service) TokenMay(secret string) (model.TokenRight, error) {
	if !strings.HasPrefix(secret, tokenPrefix) {
		return "", nil
	}
	return s.repo.TokenMay(digest(secret))
}
