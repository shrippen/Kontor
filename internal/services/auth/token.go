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
	// ErrSignedOut means the sign-in a token was to be made in holds no more.
	ErrSignedOut = model.BadInput("signed out meanwhile")
	// ErrNoToken means there is no token of this number.
	ErrNoToken = model.NotFound("no such token")
)

// NewToken makes a token of the HTTP API (A-13) and returns its secret, which
// is told this once: only its SHA-256 is kept. session is the sign-in it is made
// in, "" for the command line: once that person may not enter any more, the
// token does not hold either.
func (s *Service) NewToken(name string, may model.TokenRight, session string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > nameLimit || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrTokenName
	}
	if may != model.TokenReads && may != model.TokenWrites {
		return "", ErrTokenRight
	}
	person, err := s.personIn(session)
	if err != nil {
		return "", err
	}
	random, err := randomHex()
	if err != nil {
		return "", err
	}
	secret := tokenPrefix + random
	return secret, s.repo.AddToken(name, digest(secret), person, may, s.now())
}

// personIn is who a sign-in that holds came from.
func (s *Service) personIn(session string) (string, error) {
	if session == "" {
		return byPassword, nil
	}
	holds, err := s.SignedIn(session)
	if err != nil {
		return "", err
	}
	if !holds {
		return "", ErrSignedOut
	}
	_, person, _, err := s.repo.Session(digest(session))
	return person, err
}

// Tokens lists the tokens of the API.
func (s *Service) Tokens() ([]model.Token, error) {
	tokens, err := s.repo.Tokens()
	for i := range tokens {
		tokens[i].Barred = !s.stillAllowed(tokens[i].Person)
	}
	return tokens, err
}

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

// TokenMay says what the token of this secret may do; "" if none holds, as when
// who made it may not enter any more.
func (s *Service) TokenMay(secret string) (model.TokenRight, error) {
	if !strings.HasPrefix(secret, tokenPrefix) {
		return "", nil
	}
	may, person, err := s.repo.TokenMay(digest(secret))
	if err != nil || !s.stillAllowed(person) {
		return "", err
	}
	return may, nil
}
