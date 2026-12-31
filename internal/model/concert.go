package model

// Concerts (#378): what is announced of the artists the owner cares about.

// ConcertStatus is what a source says happened to a concert, "" for nothing.
type ConcertStatus string

const (
	ConcertCancelled   ConcertStatus = "cancelled"
	ConcertPostponed   ConcertStatus = "postponed"
	ConcertRescheduled ConcertStatus = "rescheduled"
)

// Point is a place on earth, in degrees.
type Point struct{ Lat, Lon float64 }

// Venue is where a concert is, as far as its source says.
type Venue struct {
	ID      string // of the place at MusicBrainz, "" else
	Name    string
	City    string
	Country string // two letters, "" if unknown
	At      *Point // nil: not known
}

// Concert is one announced concert of an artist, as one source tells it.
type Concert struct {
	Source OutsideService
	ID     string // at the source
	Artist string // ID of MusicBrainz
	Title  string
	Date   string // as DateFormat
	Time   string // "20:00", or ""
	Status ConcertStatus
	Venue  Venue
	URL    string
}
