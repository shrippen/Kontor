package apply

import (
	"kontor/internal/files/audio"
	"kontor/internal/model"
)

// dropStale takes out of the copy what would still say the old text once the
// tags are written, and returns the names of the items: an old subtitle in
// "©st3", of books and music alike, and for books the twins.
func dropStale(half string, tags model.Tags, others twins) ([]string, error) {
	dropped, err := audio.DropSubtitle(half, tags)
	if err != nil || others != dropTwins {
		return dropped, err
	}
	more, err := audio.DropTwins(half, tags)
	return append(dropped, more...), err
}
