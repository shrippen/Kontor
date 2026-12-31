package repos

import (
	"database/sql"
	"errors"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Concerts holds the announced concerts and what was asked for them (#378).
type Concerts struct{ db *sql.DB }

// NewConcerts returns the store on d.
func NewConcerts(d *sql.DB) *Concerts { return &Concerts{db: d} }

// Replace puts what a source answered about an artist in place of what it said
// before, and notes the ask.
func (r *Concerts) Replace(source model.OutsideService, artist string, concerts []model.Concert, at time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM concerts WHERE source = ? AND artist = ?", source, artist); err != nil {
			return err
		}
		for _, c := range concerts {
			var lat, lon sql.NullFloat64
			if p := c.Venue.At; p != nil {
				lat, lon = sql.NullFloat64{Float64: p.Lat, Valid: true}, sql.NullFloat64{Float64: p.Lon, Valid: true}
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO concerts
				(source, artist, id, title, date, time, status, url, venue_id, venue, city, country, lat, lon, fetched)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				source, artist, c.ID, c.Title, c.Date, c.Time, c.Status, c.URL, c.Venue.ID, c.Venue.Name, c.Venue.City, c.Venue.Country,
				lat, lon, at.Unix()); err != nil {
				return err
			}
		}
		return setAsked(tx, source, artist, Tried{At: at, OK: true})
	})
}

// All returns the stored concerts by date; those of Ticketmaster only if
// fetched since then.
func (r *Concerts) All(since time.Time) ([]model.Concert, error) {
	return collect(r.db, `SELECT source, artist, id, title, date, time, status, url, venue_id, venue, city, country, lat, lon
		FROM concerts WHERE source <> ? OR fetched >= ? ORDER BY date, time, artist, source, id`,
		[]any{model.ServiceTicketmaster, since.Unix()}, func(row scanner) (model.Concert, error) {
			var c model.Concert
			var lat, lon sql.NullFloat64
			err := row.Scan(&c.Source, &c.Artist, &c.ID, &c.Title, &c.Date, &c.Time, &c.Status, &c.URL,
				&c.Venue.ID, &c.Venue.Name, &c.Venue.City, &c.Venue.Country, &lat, &lon)
			c.Venue.At = pointOf(lat, lon)
			return c, err
		})
}

func pointOf(lat, lon sql.NullFloat64) *model.Point {
	if !lat.Valid || !lon.Valid {
		return nil
	}
	return &model.Point{Lat: lat.Float64, Lon: lon.Float64}
}

// Expire forgets what Ticketmaster told before a time.
func (r *Concerts) Expire(before time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM concerts WHERE source = ? AND fetched < ?", model.ServiceTicketmaster, before.Unix()); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM concert_attractions WHERE asked < ?", before.Unix())
		return err
	})
}

// DropPast forgets the concerts before a day.
func (r *Concerts) DropPast(today string) error {
	_, err := r.db.Exec("DELETE FROM concerts WHERE date < ?", today)
	return err
}

// Asked returns the asks of one source, by artist.
func (r *Concerts) Asked(source model.OutsideService) (map[string]Tried, error) {
	return keyed(r.db, "SELECT artist, asked, ok FROM concert_asked WHERE source = ?", []any{source}, func(row scanner) (string, Tried, error) {
		var artist string
		var at int64
		var t Tried
		err := row.Scan(&artist, &at, &t.OK)
		t.At = time.Unix(at, 0)
		return artist, t, err
	})
}

// SetAsked notes an ask.
func (r *Concerts) SetAsked(source model.OutsideService, artist string, t Tried) error {
	return setAsked(r.db, source, artist, t)
}

func setAsked(tx execer, source model.OutsideService, artist string, t Tried) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO concert_asked (source, artist, asked, ok) VALUES (?, ?, ?, ?)", source, artist, t.At.Unix(), t.OK)
	return err
}

// Attraction is Ticketmaster's ID of an artist ("" for none) and when it was
// asked for, zero if never.
func (r *Concerts) Attraction(artist string) (string, time.Time, error) {
	var id string
	var at int64
	err := r.db.QueryRow("SELECT attraction, asked FROM concert_attractions WHERE artist = ?", artist).Scan(&id, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return id, time.Unix(at, 0), err
}

// SetAttraction keeps it.
func (r *Concerts) SetAttraction(artist, attraction string, at time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO concert_attractions (artist, attraction, asked) VALUES (?, ?, ?)", artist, attraction, at.Unix())
	return err
}

// Places returns the places asked for since a time, by ID.
func (r *Concerts) Places(since time.Time) (map[string]model.Venue, error) {
	return keyed(r.db, "SELECT id, name, city, lat, lon FROM concert_places WHERE asked >= ?", []any{since.Unix()},
		func(row scanner) (string, model.Venue, error) {
			var v model.Venue
			var lat, lon sql.NullFloat64
			err := row.Scan(&v.ID, &v.Name, &v.City, &lat, &lon)
			v.At = pointOf(lat, lon)
			return v.ID, v, err
		})
}

// SetPlaces keeps places.
func (r *Concerts) SetPlaces(places []model.Venue, at time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, v := range places {
			var lat, lon sql.NullFloat64
			if p := v.At; p != nil {
				lat, lon = sql.NullFloat64{Float64: p.Lat, Valid: true}, sql.NullFloat64{Float64: p.Lon, Valid: true}
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO concert_places (id, name, city, lat, lon, asked) VALUES (?, ?, ?, ?, ?, ?)",
				v.ID, v.Name, v.City, lat, lon, at.Unix()); err != nil {
				return err
			}
		}
		return nil
	})
}

// SourceState is when a source was last asked, and why that failed.
type SourceState struct {
	Trouble model.SourceTrouble
	Ran     time.Time
}

// SetSource notes a run of a source.
func (r *Concerts) SetSource(source model.OutsideService, trouble model.SourceTrouble, at time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO concert_sources (source, trouble, ran) VALUES (?, ?, ?)", source, trouble, at.Unix())
	return err
}

// Sources returns those that were asked.
func (r *Concerts) Sources() (map[model.OutsideService]SourceState, error) {
	return keyed(r.db, "SELECT source, trouble, ran FROM concert_sources", nil, func(row scanner) (model.OutsideService, SourceState, error) {
		var source model.OutsideService
		var at int64
		var s SourceState
		err := row.Scan(&source, &s.Trouble, &at)
		s.Ran = time.Unix(at, 0)
		return source, s, err
	})
}
