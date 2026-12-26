package model

import "time"

// Token is one access to the HTTP API (A-13), without the secret.
type Token struct {
	ID      int64
	Name    string
	Created time.Time
}
