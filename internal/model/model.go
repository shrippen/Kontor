// Package model holds the types and names every block may use. No logic
// beyond small helpers, no I/O.
package model

import "time"

// Root is one of the folders Kontor works in. A Place names a file by root
// and relative path, so a stored change survives a moved mount point.
type Root string

const (
	RootInbox   Root = "inbox"
	RootLibrary Root = "library"
	RootTrash   Root = "trash"
)

// Place is a file or folder below a root, e.g. library + "Artist/[2018] Album".
type Place struct {
	Root Root
	Rel  string
}

func (p Place) String() string { return string(p.Root) + ":" + p.Rel }

// Tags maps a tag name to its values. In a wish, an empty list means
// "remove this tag"; a name that is absent stays as it is.
type Tags map[string][]string

// Tag names more than one block needs, spelled as wrkit normalizes them. A
// name only one block uses stays there, as text.
const (
	TagAlbum          = "ALBUM"
	TagAlbumArtist    = "ALBUMARTIST"
	TagAlbumComment   = "MUSICBRAINZ_ALBUMCOMMENT"
	TagArtist         = "ARTIST"
	TagDate           = "DATE"
	TagCompilation    = "COMPILATION"
	TagDisc           = "DISCNUMBER"
	TagDiscSubtitle   = "DISCSUBTITLE"
	TagGenre          = "GENRE"
	TagOriginalDate   = "ORIGINALDATE"
	TagReleaseCountry = "RELEASECOUNTRY"
	TagReleaseID      = "MUSICBRAINZ_ALBUMID"
	TagReleaseType    = "RELEASETYPE"
	TagTitle          = "TITLE"
	TagTrack          = "TRACKNUMBER"
)

// Track is an audio file as it lies on disk.
type Track struct {
	Place  Place
	Size   int64
	Length time.Duration
	Tags   Tags
}

// Folder is what a scan found: the audio files and the names of the rest.
type Folder struct {
	Place  Place
	Tracks []Track
	Others []string
}

// Release is a proposal for the tags of an album, e.g. from MusicBrainz.
type Release struct {
	ID     string
	Tracks []ReleaseTrack
}

// ReleaseTrack is the proposal for one track, in playing order.
type ReleaseTrack struct {
	Length time.Duration
	Tags   Tags
}

// Album is a row of the catalogue, read from the files.
type Album struct {
	Folder    string
	Artist    string
	Title     string
	Year      int
	Type      string
	ReleaseID string
	Tracks    int
}
