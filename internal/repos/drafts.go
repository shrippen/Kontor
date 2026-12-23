package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kontor/internal/model"
)

// Drafts keeps the entries for MusicBrainz, by the name of the inbox folder.
type Drafts struct{ db *sql.DB }

// NewDrafts returns the store on d.
func NewDrafts(d *sql.DB) *Drafts { return &Drafts{db: d} }

// Get returns the draft of a folder; ok says whether there is one.
func (r *Drafts) Get(name string) (out model.StoredDraft, ok bool, err error) {
	var draft, known string
	var read, checked int64
	err = r.db.QueryRow("SELECT draft, read, known, checked, files, bytes FROM drafts WHERE name = ?", name).Scan(&draft, &read, &known, &checked, &out.Files, &out.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.Read = time.Unix(read, 0)
	if checked != 0 {
		out.Checked = time.Unix(checked, 0)
	}
	return out, true, errors.Join(json.Unmarshal([]byte(draft), &out.Draft), json.Unmarshal([]byte(known), &out.Known))
}

// Set stores what the files say, in place of any draft before.
func (r *Drafts) Set(name string, draft model.Draft, read time.Time) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO drafts (name, draft, read) VALUES (?, ?, ?)", name, string(data), read.Unix())
	return err
}

// SetFiles keeps what the folder held when the draft fitted it.
func (r *Drafts) SetFiles(name string, files int, bytes int64) error {
	_, err := r.db.Exec("UPDATE drafts SET files = ?, bytes = ? WHERE name = ?", files, bytes, name)
	return err
}

// Change stores what the owner made of a draft. What MusicBrainz knew was
// asked for the draft before.
func (r *Drafts) Change(name string, draft model.Draft) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE drafts SET draft = ?, known = '[]', checked = 0 WHERE name = ?", string(data), name)
	return err
}

// SetKnown keeps the releases MusicBrainz has for a draft, unless the draft
// changed since.
func (r *Drafts) SetKnown(name string, asked model.Draft, known []model.Candidate, at time.Time) error {
	draft, err := json.Marshal(asked)
	if err != nil {
		return err
	}
	data, err := json.Marshal(known)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE drafts SET known = ?, checked = ? WHERE name = ? AND draft = ?", string(data), at.Unix(), name, string(draft))
	return err
}

// Names lists the folders that have a draft, the newest first.
func (r *Drafts) Names() ([]string, error) {
	rows, err := r.db.Query("SELECT name FROM drafts ORDER BY read DESC, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// Sources returns what other places say of the album of a folder.
func (r *Drafts) Sources(name string) ([]model.DraftSource, error) {
	rows, err := r.db.Query("SELECT sources FROM draft_sources WHERE name = ? ORDER BY place", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.DraftSource
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var some []model.DraftSource
		if err := json.Unmarshal([]byte(data), &some); err != nil {
			return nil, err
		}
		out = append(out, some...)
	}
	return out, rows.Err()
}

// SetSources keeps what one place says, instead of what it said before;
// none removes it.
func (r *Drafts) SetSources(name, place string, sources []model.DraftSource) error {
	if len(sources) == 0 {
		_, err := r.db.Exec("DELETE FROM draft_sources WHERE name = ? AND place = ?", name, place)
		return err
	}
	data, err := json.Marshal(sources)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO draft_sources (name, place, sources) VALUES (?, ?, ?)", name, place, string(data))
	return err
}
