package model

import "time"

// Artist is one answer of a search for an artist to watch (B-01).
type Artist struct {
	ID      string
	Name    string
	Comment string // tells namesakes apart, e.g. "UK rock band"
	Country string // e.g. GB
	Score   int    // how well the name matches, 0 to 100
}

// ReleaseGroup is one work of an artist, whatever its editions (L-06).
type ReleaseGroup struct {
	ID        string
	Title     string
	Type      string   // e.g. Album
	Secondary []string // e.g. Compilation, Live
	FirstDate string   // as known: 2026, 2026-12 or 2026-12-23
	Comment   string
}

// Kinds of release, as MusicBrainz names them. A release group has one
// primary kind and any number of secondary ones (B-02).
const (
	KindAlbum       = "Album"
	KindEP          = "EP"
	KindSingle      = "Single"
	KindLive        = "Live"
	KindCompilation = "Compilation"
	KindSoundtrack  = "Soundtrack"
	KindRemix       = "Remix"
)

// DateFormat is how a full date of MusicBrainz is written.
const DateFormat = "2006-01-02"

// VariousArtistsID is MusicBrainz' artist for compilations.
const VariousArtistsID = "89ad4ac3-39f7-470e-963a-56509c546377"

// Watched is an artist the owner watches, with the profile (B-01, B-02).
type Watched struct {
	ID    string // of MusicBrainz
	Name  string
	Since string   // releases from this day on are told, e.g. 2026-12-23
	Kinds []string // the kinds wanted, e.g. Album, Live
	Added time.Time

	Mode    WatchMode
	Quality Quality // to fetch it in
}

// WatchMode says what happens to a new release of an artist (B-02).
type WatchMode string

const (
	WatchTell  WatchMode = "tell"  // told and listed; the owner fetches it or not
	WatchFetch WatchMode = "fetch" // fetched at once
)

// Handed is a release given to the downloads.
type Handed struct {
	Download int64
	State    DownloadState // "" once the download was deleted
	At       time.Time     // first given
	Ended    time.Time     // the last try
	Quality  Quality       // as asked for
	Have     bool          // it failed as the library has the album
}

// NewsState says what became of a new release.
type NewsState string

const (
	NewsTold   NewsState = "told"   // a message named it
	NewsHidden NewsState = "hidden" // the owner does not want to see it
)

// News is a release of watched artists that the library lacks.
type News struct {
	Group   ReleaseGroup
	Artists []string      // the watched artists it belongs to
	By      Watched       // the first of them, or the first that fetches at once
	Out     bool          // surely, and surely since the day of By
	Got     DownloadState // of its download, "" without one
}

// Credit is what an album of the library says of its artist and its work.
type Credit struct {
	Folder   string
	Artist   string // the album artist's name
	ArtistID string // "" unless the album names exactly one
	GroupID  string // its release group, or ""
}

// Work is a release group with the album of the library that holds it.
type Work struct {
	Group  ReleaseGroup
	Folder string // "" when the library lacks it

	Got    DownloadState // of its download, "" without one
	Coming bool          // announced for a later day
}

// Section is the works of one kind, e.g. "Album · Live".
type Section struct {
	Kind  string // "" when MusicBrainz names none
	Works []Work
}

// Hit is a sure release for an album that waited in the inbox (W-03).
type Hit struct {
	Folder    string
	ReleaseID string
	Artist    string
	Title     string
}
