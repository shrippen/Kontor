package model

import "time"

// PlaceState is how the measuring of a folder ended.
type PlaceState string

const (
	PlaceOK      PlaceState = "ok"
	PlaceMissing PlaceState = "missing" // not there
	PlaceSilent  PlaceState = "silent"  // no answer in time
	PlaceFailed  PlaceState = "failed"
)

// HealthPlace is a folder as last measured. Two with one Disk share it.
type HealthPlace struct {
	Name   string
	State  PlaceState
	Disk   uint64
	Free   int64 // bytes
	Memory bool  // the disk lies in memory
}

// HealthDay is the value of one day, "2026-12-27".
type HealthDay struct {
	Day   string
	Value int64
}

// HealthScan is how the last scan of a library ended.
type HealthScan struct {
	Library string // MusicLibrary for the music
	Ended   time.Time
	Problem string // "": it ended well

	Items, Read, Gone int // albums or books
}

// OutsideService names a service Kontor asks.
type OutsideService string

const (
	ServiceMusicBrainz  OutsideService = "musicbrainz"
	ServiceCoverArt     OutsideService = "coverart"
	ServiceLyrics       OutsideService = "lyrics"
	ServiceLastfm       OutsideService = "lastfm"
	ServiceAcoustID     OutsideService = "acoustid"
	ServiceDiscogs      OutsideService = "discogs"
	ServiceDeezer       OutsideService = "deezer"
	ServiceListenBrainz OutsideService = "listenbrainz"
	ServiceAudible      OutsideService = "audible" // with Audnexus
	ServiceNavidrome    OutsideService = "navidrome"
	ServiceNotify       OutsideService = "notify"
	ServiceTicketmaster OutsideService = "ticketmaster"
)

// OutsideProblem says why a request failed, without its address or words.
type OutsideProblem string

const (
	OutsideAnswered    OutsideProblem = "" // no failure
	OutsideStatus      OutsideProblem = "status"
	OutsideTimeout     OutsideProblem = "timeout"
	OutsideRefused     OutsideProblem = "refused"
	OutsideUnknownHost OutsideProblem = "host"
	OutsideCertificate OutsideProblem = "certificate"
	OutsideSilent      OutsideProblem = "silent" // no valid answer
	OutsidePro         OutsideProblem = "pro"    // it asks for a paid account
	OutsideKey         OutsideProblem = "key"    // it does not take the key
)

// Outside is what Kontor last heard of a service; a zero time: never.
type Outside struct {
	Name       OutsideService
	OK, Failed time.Time
	Problem    OutsideProblem // of the last failure
	Status     int            // of HTTP, for OutsideStatus
	Misset     bool           // its address is none: it is never asked
}
