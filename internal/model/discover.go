package model

import "fmt"

// Discover (#285): music that fits the collection and is not in it.

// ErrProRequired is ErrKeyRefused for a key whose account lacks the paid plan
// the call needs.
var ErrProRequired = fmt.Errorf("%w: Last.fm asks for a Pro account", ErrKeyRefused)

// AlbumArtist is an artist of an album as the files name them, by ID or name;
// the other is "".
type AlbumArtist struct {
	Folder string
	ID     string // of MusicBrainz
	Name   string
}

// Seed is an artist of the collection to look for more like.
type Seed struct {
	ID     string // of MusicBrainz
	Name   string
	Weight float64 // how much the owner likes them
}

// SimilarAnswer is what one source named as similar to a seed.
type SimilarAnswer struct {
	Seed    string   // its ID
	Artists []Artist // the closest first; ID "" where the source has none
}

// Similar is an artist the collection lacks.
type Similar struct {
	Artist  Artist
	Because []string // names of seeds, the strongest first
}

// Missing is a studio album the collection lacks of one of its artists.
type Missing struct {
	ArtistID string
	Artist   string
	Group    ReleaseGroup
}

// HiddenKind says what the owner does not want to be shown.
type HiddenKind string

const (
	HiddenArtist HiddenKind = "artist"
	HiddenAlbum  HiddenKind = "album"
)

// Hidden is a suggestion the owner put aside. ID is "" for an artist only
// known by name.
type Hidden struct {
	Kind HiddenKind
	ID   string
	Name string
}

// Played is how often the owner heard an album of an artist.
type Played struct {
	Artist string
	Plays  int
}

// SourceTrouble is why a source of suggestions could not be asked last time.
type SourceTrouble string

const (
	TroubleNone   SourceTrouble = ""
	TroubleKey    SourceTrouble = "key" // the service refuses the key
	TroublePro    SourceTrouble = "pro" // it asks for a paid account
	TroubleAnswer SourceTrouble = "answer"
	TroubleBusy   SourceTrouble = "busy" // it takes no more requests for now
)
