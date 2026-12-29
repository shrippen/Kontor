package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/model"
)

// Volumes holds what Audible said of the series of the libraries of
// audiobooks.
type Volumes struct{ db *sql.DB }

// NewVolumes returns the store on d.
func NewVolumes(d *sql.DB) *Volumes { return &Volumes{db: d} }

// AskedSeries is the last ask about a series of a library.
type AskedSeries struct {
	Library, Series string // Series by model.SeriesKey
	At              time.Time
	Answer          *model.SeriesAnswer // the last there was; nil: none yet
	Failed          string              // why the last ask failed, or ""
}

// All returns every series that was asked about.
func (r *Volumes) All() ([]AskedSeries, error) {
	return collect(r.db, "SELECT library, series, asked, answer, failed FROM series_asked ORDER BY library, series",
		nil, func(row scanner) (AskedSeries, error) {
			var a AskedSeries
			var at int64
			var answer string
			if err := row.Scan(&a.Library, &a.Series, &at, &answer, &a.Failed); err != nil {
				return a, err
			}
			a.At = time.Unix(at, 0)
			if answer == "" {
				return a, nil
			}
			return a, json.Unmarshal([]byte(answer), &a.Answer)
		})
}

// Put keeps the last ask about a series.
func (r *Volumes) Put(a AskedSeries) error {
	answer := []byte{}
	if a.Answer != nil {
		var err error
		if answer, err = json.Marshal(a.Answer); err != nil {
			return err
		}
	}
	_, err := r.db.Exec("INSERT OR REPLACE INTO series_asked (library, series, asked, answer, failed) VALUES (?, ?, ?, ?, ?)",
		a.Library, a.Series, a.At.Unix(), string(answer), a.Failed)
	return err
}

// Drop forgets a series that is no longer on the shelf.
func (r *Volumes) Drop(library, series string) error {
	_, err := r.db.Exec("DELETE FROM series_asked WHERE library = ? AND series = ?", library, series)
	return err
}
