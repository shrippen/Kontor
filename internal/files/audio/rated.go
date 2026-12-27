package audio

import (
	"bytes"
	"slices"
)

// ratingFrames are the ID3v2 frames of the ratings players keep.
var ratingFrames = []string{"POPM", "POP"}

// Rated says whether a file with an ID3v2 tag holds a rating of a player.
// TagLib does not show it as a tag. The frame is "email\0", the rating (0: none)
// and a counter.
func Rated(path string) (rated bool, err error) {
	err = eachFrame(path, func(name string, data []byte) {
		if !slices.Contains(ratingFrames, name) {
			return
		}
		_, rest, found := bytes.Cut(data, []byte{0})
		rated = rated || found && len(rest) > 0 && rest[0] != 0
	})
	return rated, err
}
