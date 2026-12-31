package model

import (
	"math"
	"strconv"
	"time"
)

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

// What the sources send as day, time and place is checked here.

// IsDay says whether s is a day, as DateFormat.
func IsDay(s string) bool {
	_, err := time.Parse(DateFormat, s)
	return err == nil
}

// ClockOf is the "20:00" that s starts with, "" for no time.
func ClockOf(s string) string {
	const layout = "15:04"
	if len(s) < len(layout) {
		return ""
	}
	if _, err := time.Parse(layout, s[:len(layout)]); err != nil {
		return ""
	}
	return s[:len(layout)]
}

// PointOf reads coordinates in degrees; nil for none on earth. 0/0 lies in the
// sea: it stands for a venue nobody has placed.
func PointOf(lat, lon string) *Point {
	a, errA := strconv.ParseFloat(lat, 64)
	b, errB := strconv.ParseFloat(lon, 64)
	// Written so that "not a number" fails too.
	if errA != nil || errB != nil || !(math.Abs(a) <= 90 && math.Abs(b) <= 180) || a == 0 && b == 0 {
		return nil
	}
	return &Point{Lat: a, Lon: b}
}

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
