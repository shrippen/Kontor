package audio

import (
	"errors"

	"kontor/internal/model"
)

// MaxTags is how much text the tags of a file may hold. Real ones have some
// KB; a file made for it could fill the memory with them.
const MaxTags = 1 << 20

// ErrTags says that the tags of a file hold more than anyone wrote.
var ErrTags = errors.New("the tags are too large")

// subtitleItem is where other programs write a subtitle; ffmpeg, and so
// audiobookshelf, reads it as "subtitle". TagLib does not know it: it keeps
// SUBTITLE in an own item, and leaves this one as it is.
const subtitleItem = "\xa9st3"

// Subtitle is the subtitle of an M4A file in "©st3", or nil. A file whose
// items cannot be walked has none: what TagLib reads of it still counts. More
// than MaxTags is ErrTags.
func Subtitle(path string) ([]string, error) {
	if !HasItems(path) {
		return nil, nil
	}
	file, err := open(path)
	if err != nil {
		return nil, nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, nil
	}

	// Only this item is read: the pictures beside it may be large.
	src, out, total := source{file: file, size: info.Size()}, map[string][]string{}, int64(0)
	err = src.items(0, src.size, itemPath, func(kind string, start, end int64) error {
		if kind != subtitleItem {
			return nil
		}
		if total += end - start; total > MaxTags {
			return ErrTags
		}
		return src.item(kind, start, end, src.text, out)
	})
	if errors.Is(err, ErrTags) {
		return nil, err
	}
	if err != nil {
		return nil, nil
	}
	return out[subtitleItem], nil
}

// DropSubtitle takes "©st3" out of a file whose SUBTITLE is written or emptied,
// and returns its name: the old text would come back. As after DropTwins,
// writing the tags must follow.
func DropSubtitle(path string, tags model.Tags) ([]string, error) {
	if _, asked := tags[model.TagSubtitle]; !asked {
		return nil, nil
	}
	return drop(path, func(item string) bool { return item == subtitleItem })
}
