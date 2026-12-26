package repos

import (
	"database/sql"
	"errors"
	"time"

	"kontor/internal/db"
)

// metaPassword names the hash of the password in meta.
const metaPassword = "password"

// Auth keeps the password's hash and who is signed in.
type Auth struct{ db *sql.DB }

// NewAuth returns the store on d.
func NewAuth(d *sql.DB) *Auth { return &Auth{db: d} }

// Password returns the hash of the password; "" if none is set.
func (r *Auth) Password() (string, error) {
	var hash string
	err := r.db.QueryRow("SELECT value FROM meta WHERE name = ?", metaPassword).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

// SetPassword stores a new hash and signs everyone out.
func (r *Auth) SetPassword(hash string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", metaPassword, hash); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM sessions")
		return err
	})
}

// AddSession notes a new sign-in; person says who it came from, "" for the
// password.
func (r *Auth) AddSession(token, person string, now time.Time) error {
	_, err := r.db.Exec("INSERT INTO sessions (token, person, created) VALUES (?, ?, ?)", token, person, now.Unix())
	return err
}

// Session tells when a sign-in began and who it came from; false if there is
// none.
func (r *Auth) Session(token string) (time.Time, string, bool, error) {
	var created int64
	var person string
	err := r.db.QueryRow("SELECT created, person FROM sessions WHERE token = ?", token).Scan(&created, &person)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, "", false, nil
	}
	return time.Unix(created, 0), person, err == nil, err
}

// DropSession signs one out.
func (r *Auth) DropSession(token string) error {
	_, err := r.db.Exec("DELETE FROM sessions WHERE token = ?", token)
	return err
}

// DropBefore removes sign-ins older than a time.
func (r *Auth) DropBefore(t time.Time) error {
	_, err := r.db.Exec("DELETE FROM sessions WHERE created < ?", t.Unix())
	return err
}
