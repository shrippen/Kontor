package model

import "time"

// Token is one access to the HTTP API (A-13), without the secret.
type Token struct {
	ID      int64
	Name    string
	May     TokenRight
	Created time.Time
}

// TokenRight is what a token may do.
type TokenRight string

const (
	TokenReads  TokenRight = "read"  // and start a scan or a search
	TokenWrites TokenRight = "write" // also store previews and take changes back
)
