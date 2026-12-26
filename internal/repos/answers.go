package repos

import (
	"database/sql"
	"errors"
	"time"
)

// Answers holds what other services answered; an answer "" says they had
// nothing.
type Answers struct{ db *sql.DB }

// NewAnswers returns the store on d.
func NewAnswers(d *sql.DB) *Answers { return &Answers{db: d} }

// Since bounds how old an answer may be: asked after Found, or after
// Missed for "nothing there".
type Since struct{ Found, Missed time.Time }

// Get returns the stored answer to a request, unless it is older than since
// allows; ok says whether there is one.
func (r *Answers) Get(service, request string, since Since) (answer string, ok bool, err error) {
	err = r.db.QueryRow(`SELECT answer FROM answers WHERE service = ? AND request = ?
		AND asked > CASE answer WHEN '' THEN ? ELSE ? END`,
		service, request, since.Missed.UnixNano(), since.Found.UnixNano()).Scan(&answer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return answer, err == nil, err
}

// Set stores, or replaces, the answer to a request.
func (r *Answers) Set(service, request, answer string, asked time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO answers (service, request, answer, asked) VALUES (?, ?, ?, ?)",
		service, request, answer, asked.UnixNano())
	return err
}

// Delete forgets the answer to a request.
func (r *Answers) Delete(service, request string) error {
	_, err := r.db.Exec("DELETE FROM answers WHERE service = ? AND request = ?", service, request)
	return err
}

// Expire deletes the answers older than since allows.
func (r *Answers) Expire(since Since) error {
	_, err := r.db.Exec("DELETE FROM answers WHERE asked <= CASE answer WHEN '' THEN ? ELSE ? END",
		since.Missed.UnixNano(), since.Found.UnixNano())
	return err
}

// Kept is the answers of one kind of service, kept as long as they count:
// found what they had, missed "nothing there"; 0 keeps none of its kind.
type Kept struct {
	answers       *Answers
	found, missed time.Duration
}

// For returns the answers as a driver keeps and recalls them.
func (r *Answers) For(found, missed time.Duration) Kept {
	return Kept{answers: r, found: found, missed: missed}
}

// Recall is Get of what still counts now.
func (k Kept) Recall(service, request string) (string, bool, error) {
	now := time.Now()
	return k.answers.Get(service, request, Since{Found: now.Add(-k.found), Missed: now.Add(-k.missed)})
}

// Keep stores an answer. One not to be kept takes the older one with it,
// which would else come back.
func (k Kept) Keep(service, request, answer string) error {
	lasts := k.found
	if answer == "" {
		lasts = k.missed
	}
	if lasts == 0 {
		return k.answers.Delete(service, request)
	}
	return k.answers.Set(service, request, answer, time.Now())
}
