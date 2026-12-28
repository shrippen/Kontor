package repos

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Offers holds the pictures to choose from, by their owner.
type Offers struct{ db *sql.DB }

// NewOffers returns the store on d.
func NewOffers(d *sql.DB) *Offers { return &Offers{db: d} }

const missedSep = ","

// MaxStored is how many bytes of pictures from elsewhere are kept per owner:
// the database is backed up every day.
const MaxStored = 60 << 20

// Looked is when an owner was searched for, zero if never.
type Looked struct {
	At      time.Time
	Missed  []model.PictureSource // the services that failed
	LeftOut int                   // pictures over MaxStored
}

// Found replaces what a search found before, but keeps uploads, and notes the
// search. leftOut counts the pictures the search had no room for.
func (r *Offers) Found(owner string, found []model.Offer, missed []model.PictureSource, leftOut int, now time.Time) error {
	names := make([]string, len(missed))
	for i, source := range missed {
		names[i] = string(source)
	}
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM picture_offers WHERE owner = ? AND source <> ?", owner, model.SourceUpload); err != nil {
			return err
		}
		for _, offer := range found {
			kept, err := addOffer(tx, owner, offer, now)
			if err != nil {
				return err
			}
			if !kept {
				leftOut++
			}
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO picture_looks (owner, looked, missed, left_out) VALUES (?, ?, ?, ?)", owner, now.UnixNano(), strings.Join(names, missedSep), leftOut)
		return err
	})
}

// Add keeps one more picture of an owner; kept is false if there is no room.
func (r *Offers) Add(owner string, offer model.Offer, now time.Time) (kept bool, err error) {
	err = db.Tx(r.db, func(tx *sql.Tx) error {
		kept, err = addOffer(tx, owner, offer, now)
		return err
	})
	return kept, err
}

// addOffer adds a picture unless it is there; false if it has no room. One that
// was found and is uploaded now counts as uploaded.
func addOffer(tx *sql.Tx, owner string, o model.Offer, now time.Time) (bool, error) {
	var there, stored int
	err := tx.QueryRow(`SELECT count(*) FILTER (WHERE sum = ? AND medium = ?), coalesce(sum(length(picture)), 0)
		FROM picture_offers WHERE owner = ?`, o.Sum, o.Medium, owner).Scan(&there, &stored)
	if err != nil {
		return true, err
	}
	if there > 0 {
		if o.Source == model.SourceUpload {
			// What lies on the disk (place) stays what it is.
			_, err = tx.Exec("UPDATE picture_offers SET source = ? WHERE owner = ? AND sum = ? AND medium = ? AND place = ''", o.Source, owner, o.Sum, o.Medium)
		}
		return true, err
	}

	place := ""
	if o.Place.Rel != "" {
		place = o.Place.String()
	}
	if stored+len(o.Picture) > MaxStored {
		return false, nil
	}
	_, err = tx.Exec(`INSERT INTO picture_offers (owner, sum, medium, source, note, address, disc, width, height, size, place, added, picture, thumb)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		owner, o.Sum, o.Medium, o.Source, o.Note, o.Address, o.Disc, o.Width, o.Height, o.Size, place, now.UnixNano(), o.Picture, o.Thumb)
	return true, err
}

// Expire forgets what was found or uploaded before oldest.
func (r *Offers) Expire(oldest time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM picture_offers WHERE added < ?", oldest.UnixNano()); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM picture_looks WHERE looked < ?", oldest.UnixNano())
		return err
	})
}

// List returns the offers of an owner in the order they were found, without
// their pictures.
func (r *Offers) List(owner string) ([]model.Offer, error) {
	rows, err := r.db.Query(`SELECT sum, source, note, address, medium, disc, width, height, size, place
		FROM picture_offers WHERE owner = ? ORDER BY added, rowid`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Offer
	for rows.Next() {
		var o model.Offer
		var place string
		if err := rows.Scan(&o.Sum, &o.Source, &o.Note, &o.Address, &o.Medium, &o.Disc, &o.Width, &o.Height, &o.Size, &place); err != nil {
			return nil, err
		}
		o.Place = placeOf(place)
		out = append(out, o)
	}
	return out, rows.Err()
}

// placeOf reads a place as Place.String writes it.
func placeOf(text string) model.Place {
	root, rel, _ := strings.Cut(text, ":")
	return model.Place{Root: model.Root(root), Rel: rel}
}

// ErrNoOffer means there is no such picture to choose.
var ErrNoOffer = model.NotFound("this picture is not there any more; search again")

// Get returns one offer with its small copy, and its picture if it is kept.
func (r *Offers) Get(owner, sum string) (model.Offer, error) {
	o := model.Offer{Sum: sum}
	var place string
	err := r.db.QueryRow("SELECT source, note, width, height, size, place, picture, thumb FROM picture_offers WHERE owner = ? AND sum = ? LIMIT 1", owner, sum).
		Scan(&o.Source, &o.Note, &o.Width, &o.Height, &o.Size, &place, &o.Picture, &o.Thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNoOffer
	}
	o.Place = placeOf(place)
	return o, err
}

// Loaded returns the picture loaded from an address before, nil if none.
func (r *Offers) Loaded(owner, address string) ([]byte, error) {
	var data []byte
	err := r.db.QueryRow("SELECT picture FROM picture_offers WHERE owner = ? AND address = ? LIMIT 1", owner, address).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// Look says when the owner was searched for last.
func (r *Offers) Look(owner string) (Looked, error) {
	var at int64
	var missed string
	var out Looked
	err := r.db.QueryRow("SELECT looked, missed, left_out FROM picture_looks WHERE owner = ?", owner).Scan(&at, &missed, &out.LeftOut)
	if errors.Is(err, sql.ErrNoRows) {
		return Looked{}, nil
	}
	if err != nil {
		return Looked{}, err
	}
	out.At = time.Unix(0, at)
	for _, name := range strings.Split(missed, missedSep) {
		if name != "" {
			out.Missed = append(out.Missed, model.PictureSource(name))
		}
	}
	return out, nil
}

// Drop forgets the offers of an owner.
func (r *Offers) Drop(owner string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM picture_offers WHERE owner = ?", owner); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM picture_looks WHERE owner = ?", owner)
		return err
	})
}
