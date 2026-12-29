package repos

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

// ErrNoDownload means there is no download with this number.
var ErrNoDownload = model.NotFound("there is no such download")

// Downloads holds what the plugins are to fetch.
type Downloads struct{ db *sql.DB }

// NewDownloads returns the store on d.
func NewDownloads(d *sql.DB) *Downloads { return &Downloads{db: d} }

const downloadCols = "plugin, ref, artist, title, barcode, tracks, url, quality, state, note, done, total, release_quality, folder, created, ended"

// Add stores a new download and returns its number.
func (r *Downloads) Add(d model.Download) (int64, error) {
	note, err := yaml.Marshal(d.Note)
	if err != nil {
		return 0, err
	}
	done, err := r.db.Exec("INSERT INTO downloads ("+downloadCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		d.Plugin, d.Ref, d.Artist, d.Title, d.Barcode, d.Tracks, d.URL, d.Quality, d.State, string(note), d.Done, d.Total,
		d.Release, d.Folder, nanos(d.Created), nanos(d.Ended))
	if err != nil {
		return 0, err
	}
	return done.LastInsertId()
}

// Skip has the numbers of new downloads begin above last.
func (r *Downloads) Skip(last int64) error {
	if _, err := r.db.Exec("UPDATE sqlite_sequence SET seq = max(seq, ?) WHERE name = 'downloads'", last); err != nil {
		return err
	}
	_, err := r.db.Exec("INSERT INTO sqlite_sequence (name, seq) SELECT 'downloads', ? WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'downloads')", last)
	return err
}

// nanos keeps "no time" as 0.
func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func fromNanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// Get returns one download.
func (r *Downloads) Get(id int64) (model.Download, error) {
	found, err := r.query("WHERE id = ?", id)
	if err != nil {
		return model.Download{}, err
	}
	if len(found) == 0 {
		return model.Download{}, ErrNoDownload
	}
	return found[0], nil
}

// All returns every download, the oldest first.
func (r *Downloads) All() ([]model.Download, error) { return r.query("") }

// Open lists the downloads that run or wait.
func (r *Downloads) Open() ([]model.Download, error) {
	return r.query("WHERE state IN (?, ?)", model.DownloadRunning, model.DownloadWaiting)
}

func (r *Downloads) query(where string, args ...any) ([]model.Download, error) {
	return collect(r.db, "SELECT id, "+downloadCols+" FROM downloads "+where+" ORDER BY created, id", args, func(row scanner) (model.Download, error) {
		var d model.Download
		var note string
		var created, ended int64
		err := row.Scan(&d.ID, &d.Plugin, &d.Ref, &d.Artist, &d.Title, &d.Barcode, &d.Tracks, &d.URL, &d.Quality,
			&d.State, &note, &d.Done, &d.Total, &d.Release, &d.Folder, &created, &ended)
		if err != nil {
			return d, err
		}
		if err := yaml.Unmarshal([]byte(note), &d.Note); err != nil {
			return d, fmt.Errorf("note of download %d: %w", d.ID, err)
		}
		d.Created, d.Ended = fromNanos(created), fromNanos(ended)
		return d, nil
	})
}

// Move changes the state of a download that is in one of from; it says
// whether it did.
func (r *Downloads) Move(id int64, to model.DownloadState, from ...model.DownloadState) (bool, error) {
	args := []any{to, id}
	for _, state := range from {
		args = append(args, state)
	}
	done, err := r.db.Exec("UPDATE downloads SET state = ? WHERE id = ? AND state IN (?"+strings.Repeat(", ?", len(from)-1)+")", args...)
	if err != nil {
		return false, err
	}
	n, err := done.RowsAffected()
	return n > 0, err
}

// Restart puts a download in one of from back in line, from the beginning.
func (r *Downloads) Restart(id int64, note model.DownloadNote, from ...model.DownloadState) error {
	text, err := yaml.Marshal(note)
	if err != nil {
		return err
	}
	args := []any{model.DownloadWaiting, string(text), id}
	for _, state := range from {
		args = append(args, state)
	}
	_, err = r.db.Exec("UPDATE downloads SET state = ?, note = ?, done = 0, total = 0, folder = '', ended = 0 WHERE id = ? AND state IN (?"+
		strings.Repeat(", ?", len(from)-1)+")", args...)
	return err
}

// Requeue puts what ran when the program ended back in line.
func (r *Downloads) Requeue() error {
	_, err := r.db.Exec("UPDATE downloads SET state = ?, done = 0, total = 0 WHERE state = ?", model.DownloadWaiting, model.DownloadRunning)
	return err
}

// Progress notes how far a running download is.
func (r *Downloads) Progress(id int64, done, total int) error {
	_, err := r.db.Exec("UPDATE downloads SET done = ?, total = ? WHERE id = ? AND state = ?", done, total, id, model.DownloadRunning)
	return err
}

// Update stores what a run found out about its download, and the address,
// which is cut once it is done. One paused or
// deleted meanwhile is left alone.
func (r *Downloads) Update(d model.Download) error {
	note, err := yaml.Marshal(d.Note)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`UPDATE downloads SET artist = ?, title = ?, release_quality = ?, url = ?, state = ?, note = ?, folder = ?, ended = ?
		WHERE id = ? AND state = ?`,
		d.Artist, d.Title, d.Release, d.URL, d.State, string(note), d.Folder, nanos(d.Ended), d.ID, model.DownloadRunning)
	return err
}

// Note stores the note of a download, whatever its state.
func (r *Downloads) Note(id int64, note model.DownloadNote) error {
	text, err := yaml.Marshal(note)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE downloads SET note = ? WHERE id = ?", string(text), id)
	return err
}

// Shorten stores the address and the note of a download as they are now.
func (r *Downloads) Shorten(d model.Download) error {
	note, err := yaml.Marshal(d.Note)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE downloads SET url = ?, note = ? WHERE id = ?", d.URL, string(note), d.ID)
	return err
}

// Delete forgets a download.
func (r *Downloads) Delete(id int64) error {
	_, err := r.db.Exec("DELETE FROM downloads WHERE id = ?", id)
	return err
}
