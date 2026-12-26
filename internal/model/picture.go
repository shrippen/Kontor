package model

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The loose pictures Navidrome reads (A-15), by name without extension and in
// any case: "Folder.JPG", "disc2.png", "artist.webp".

// coverStems are the names of an album's cover, best first.
var coverStems = []string{CoverStem, "folder", "front"}

// ArtistStem is the name of an artist's picture in a folder of the library.
const ArtistStem = "artist"

// DiscStem starts the name Kontor gives the picture of a disc: "disc2.jpg".
const DiscStem = "disc"

var discName = regexp.MustCompile(`^(?:disc|cd)(\d{0,3})$`)

// stemOf is the name without folder and extension, in lower case; "" for what
// is no picture.
func stemOf(name string) string {
	ext := path.Ext(name)
	if !PictureExts[strings.ToLower(ext)] {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(path.Base(name), ext))
}

// CoverRank is how good a name is for the cover of an album, 0 the best, or -1.
func CoverRank(name string) int { return slices.Index(coverStems, stemOf(name)) }

// DiscPicture reads the name of a disc's picture; disc is 0 if it names none.
func DiscPicture(name string) (disc int, ok bool) {
	found := discName.FindStringSubmatch(stemOf(name))
	if found == nil {
		return 0, false
	}
	disc, _ = strconv.Atoi(found[1])
	return disc, true
}

// IsArtistPicture says whether a file is the picture of an artist by its name.
func IsArtistPicture(name string) bool { return stemOf(name) == ArtistStem }
