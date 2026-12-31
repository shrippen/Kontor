package repos

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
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

// Expire deletes the answers older than since allows. Looking for them reads all, which are
// large, so that is done without the lock of the writer (#428); one asked anew meanwhile stays.
func (r *Answers) Expire(ctx context.Context, since Since) error {
	old, err := collect(r.db, "SELECT service, request, asked FROM answers WHERE asked <= CASE answer WHEN '' THEN ? ELSE ? END",
		[]any{since.Missed.UnixNano(), since.Found.UnixNano()}, func(row scanner) ([]any, error) {
			var service, request string
			var asked int64
			err := row.Scan(&service, &request, &asked)
			return []any{service, request, asked}, err
		})
	if err != nil {
		return err
	}
	return dropEach(ctx, r.db, "DELETE FROM answers WHERE service = ? AND request = ? AND asked = ?", old)
}

// Kept is the answers of one kind of service, kept as long as they count:
// found what they had, missed "nothing there"; 0 keeps none of its kind.
type Kept struct {
	answers       *Answers // nil: nothing is kept
	found, missed time.Duration
	anew          bool
}

// For returns the answers that count for this long.
func (r *Answers) For(found, missed time.Duration) Kept {
	return Kept{answers: r, found: found, missed: missed}
}

// Anew asks even with a kept answer, and keeps the new one.
func (k Kept) Anew() Kept {
	k.anew = true
	return k
}

// Answered fills into from memory, else with ask, and keeps what ask put
// there. found, of ask too, is false for "nothing there", a real answer: into
// is then not filled from memory. An error or a cancel is never kept. A
// memory that fails only costs a request.
//
//	found, err := kept.Answered(ctx, "genres", "Ann Fog", &genres, askLastFM)
func (k Kept) Answered(ctx context.Context, service, request string, into any, ask func() (bool, error)) (found bool, err error) {
	if k.answers == nil {
		return ask()
	}
	if found, ok := k.recall(service, request, into); ok {
		return found, nil
	}

	found, err = ask()
	if err != nil || ctx.Err() != nil {
		return found, err
	}
	if err := k.keep(service, request, into, found); err != nil {
		slog.Warn("keep an answer", "service", service, "err", err)
	}
	return found, nil
}

// recall fills into with the answer kept, if one still counts; ok says so.
func (k Kept) recall(service, request string, into any) (found, ok bool) {
	if k.anew {
		return false, false
	}

	now := time.Now()
	text, ok, err := k.answers.Get(service, request, Since{Found: now.Add(-k.found), Missed: now.Add(-k.missed)})
	if ok && text != "" {
		found = true
		err = json.Unmarshal([]byte(text), into)
	}
	if err != nil {
		slog.Warn("read a kept answer", "service", service, "err", err)
		return false, false
	}
	return found, ok
}

// keep stores an answer. One not to be kept takes the older one with it,
// which would else come back.
func (k Kept) keep(service, request string, answer any, found bool) error {
	lasts, text := k.missed, ""
	if found {
		data, err := json.Marshal(answer)
		if err != nil {
			return err
		}
		lasts, text = k.found, string(data)
	}
	if lasts == 0 {
		return k.answers.Delete(service, request)
	}
	return k.answers.Set(service, request, text, time.Now())
}
