package model

import (
	"errors"
	"time"
)

// Release is a proposal for the tags of an album, e.g. from MusicBrainz.
type Release struct {
	ID     string
	Tracks []ReleaseTrack
	Source []byte // the service's answer, for scoring; nil when none
}

// Query is what a search for a release knows of an inbox folder.
type Query struct {
	Artist, Album string
	Tracks        int // 0: unknown
}

// Candidate is a release a search found, with what tells it apart.
type Candidate struct {
	ReleaseID     string
	Title, Artist string
	OtherArtist   string // the name an import writes, if another: the library may have the album under either
	// MoreArtists are further names the library may have it under, one a
	// line; searches stored before lack them.
	MoreArtists   string
	Year          int
	Country       string
	Label         string
	CatalogNumber string
	Format        string // e.g. "CD" or "CD + DVD"
	Tracks        int
	Score         int     // MusicBrainz' own, 0 to 100
	Match         float64 // Kontor's, the folder's tags against the release, 0 to 100
	Missing       int     // tracks of the release the folder lacks (E-09); 0 when complete
	Unscored      string  // why there is no Match, e.g. "release has no audio tracks"; "" when scored
	Unlike        Unlike  // what of the tags lowers Match; empty in searches stored before
	ByFingerprint bool    // only the sound of the files led to it (E-16)
	// Untold means ByFingerprint while the tags name no album or no artist:
	// too little to import without asking, whatever Match says (E-05).
	Untold bool
	// Wide means only a search wider than the names in the tags found it: like
	// Untold too little to import without asking.
	Wide bool
	// BySource means the page the folder comes from names this release.
	BySource bool
	// Tied means another edition matches as well and is preferred as much,
	// but would be written otherwise: the owner chooses.
	Tied bool
	// Named means an equal one came after it because a file names this one.
	Named bool
	// Preferred means an equal one came after it by preference (E-07).
	Preferred bool
}

// Left says what took a folder of the inbox away.
type Left string

const (
	LeftStored  Left = "stored"  // an import took it into the library
	LeftTrashed Left = "trashed" // it was put in the trash
	LeftGone    Left = "gone"    // moved, removed outside Kontor, or not known
)

// Unlike names what a folder's tags say otherwise than a release.
type Unlike struct {
	Album, Artist, Label, Catalog, Barcode, Format bool
	Order                                          bool // which file is which track is not clear
	Tracks                                         int  // whose title differs
	TrackArtists                                   int  // whose artist differs
	Lacking                                        int  // without a title or an artist in the files
}

// Edition is what tells a release apart from the others of its group.
type Edition struct {
	ID             string
	Title          string
	Status         string // e.g. "Official"
	Country        string // e.g. "DE" or "XW"
	Date           string // "2001", "2001-05" or "2001-05-14"; "" unknown
	Barcode        string
	CatalogNumbers []string
	Formats        []string // of the discs that hold sound
	Tracks         int      // on those discs
}

// ErrKeyRefused means a service takes none of the keys it was given: asking
// again helps only with others.
var ErrKeyRefused = errors.New("the key is refused")

// ErrTooMany means a service wants fewer requests for now. MusicBrainz has an
// error of its own, which covers more.
var ErrTooMany = errors.New("too many requests")

// Heard is what AcoustID knows of the sound of one file (E-16).
type Heard struct {
	Releases   []HeardRelease // each once
	Recordings []string       // the MusicBrainz IDs of the recordings it is, each once
}

// HeardRelease is a release the sound of a file is known from.
type HeardRelease struct {
	ID    string
	Score float64 // how alike the sounds are, 1 at most
}

// Found is what a search found for an inbox folder: up to five releases by
// name, five by its source, five by its sound and five more editions of the
// best one, best first, or the Problem that stopped it.
type Found struct {
	Folder     string
	Changed    time.Time // the last write to any of its files when it was searched
	Files      int       // how many files it held then
	Bytes      int64     // and their size
	Searched   time.Time
	Tries      int // searches by itself since the folder changed (W-01)
	Candidates []Candidate
	Problem    string    // e.g. "no audio files"; "" when searched
	Sound      Sound     // what the folder holds, as searched
	Existing   string    // the library folder its import ran into (E-10), or ""
	Albums     []Group   // the albums its files belong to (E-12); nil: not known (searched before they were kept)
	Damaged    []Damaged // its files that are not whole (E-13); nil: not known
	// Misnamed are its files whose extension does not fit their content;
	// nil: not looked at.
	Misnamed  []Misnamed
	Unheard   bool // its sound could have helped but was not asked about: no keys, or no answer (E-16)
	BeforeM4B bool // searched when an m4b did not count as music
	HasM4B    bool // of what a folder holds now; not stored
}
