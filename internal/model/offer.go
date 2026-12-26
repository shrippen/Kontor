package model

// PictureSource says where a picture offered to the owner comes from.
type PictureSource string

const (
	SourceArchive  PictureSource = "caa"      // Cover Art Archive
	SourceDeezer   PictureSource = "deezer"   // by the ISRC of a track (C-03)
	SourceFolder   PictureSource = "folder"   // a file below the album
	SourceEmbedded PictureSource = "embedded" // inside a track
	SourceUpload   PictureSource = "upload"   // of the owner
	SourceThere    PictureSource = "there"    // a picture of the artist on disk (C-02)
	// DeezerEmpty is noted with the services that failed: Deezer was asked by
	// the owner and has no cover.
	DeezerEmpty PictureSource = "deezer.empty"
	// DeezerBlind likewise: no track has an ISRC to ask it by.
	DeezerBlind PictureSource = "deezer.noisrc"
)

// Offer is a picture found for an album or an artist, to choose from.
type Offer struct {
	Sum     string // ContentSum of the picture
	Source  PictureSource
	Note    string // which file, which entry
	Address string // where it was loaded from, to load it once
	Medium  bool   // the archive names it the picture of a disc (C-04)
	Disc    int    // the disc its comment names, 0 if none
	Width   int
	Height  int
	Size    int    // bytes
	Place   Place  // of a picture on the disk: the file or the track; else zero
	Picture []byte // of one from elsewhere, only where it is asked for
	Thumb   []byte // only where it is asked for
}
