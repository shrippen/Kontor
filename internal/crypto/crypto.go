// Package crypto encrypts the secrets Kontor keeps in its database, such as
// the session of a plugin:
//
//	KONTOR_SECRET_KEY ─ HKDF ─► key ─ AES-256-GCM(name) ─► nonce ‖ text ‖ tag
//
// The key is only in the environment. A copy of the database, as in a
// backup, says nothing without it.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
)

const (
	// purpose keeps the key apart from others made of the same secret.
	purpose = "kontor secrets 1"
	keySize = 32 // AES-256

	// A key a machine made is long and varied, one a person made up could be
	// guessed from a stolen copy.
	minLength   = 32
	minDistinct = 12
)

var (
	// errWeak means the key could be guessed.
	errWeak = errors.New("the key for secrets is too weak: make one with \"openssl rand -base64 32\"")
	// ErrOpen means the secret was stored with another key, or was altered.
	ErrOpen = errors.New("a stored secret cannot be read: is it another key than before?")
)

// sealer encrypts and decrypts with one key.
type sealer struct{ aead cipher.AEAD }

// newSealer returns one for the secret the owner set.
func newSealer(secret string) (*sealer, error) {
	distinct := map[rune]bool{}
	for _, r := range secret {
		distinct[r] = true
	}
	if len(secret) < minLength || len(distinct) < minDistinct {
		return nil, errWeak
	}

	key, err := hkdf.Key(sha256.New, []byte(secret), nil, purpose, keySize)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead}, nil
}

// Seal encrypts a text. It opens again under the same name only, so one
// stored secret cannot be put in the place of another.
func (b *sealer) Seal(name, text string) []byte {
	return b.aead.Seal(nil, nil, []byte(text), []byte(name))
}

// Open decrypts what Seal made.
func (b *sealer) Open(name string, sealed []byte) (string, error) {
	text, err := b.aead.Open(nil, nil, sealed, []byte(name))
	if err != nil {
		return "", ErrOpen
	}
	return string(text), nil
}
