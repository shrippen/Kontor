package audio

import "kontor/internal/model"

// subtitleItem is where other programs write a subtitle; ffmpeg, and so
// audiobookshelf, reads it as "subtitle". TagLib does not know it: it keeps
// SUBTITLE in an own item, and leaves this one as it is.
const subtitleItem = "\xa9st3"

// Subtitle is the subtitle of an M4A file in "©st3", or nil. A file whose
// items cannot be walked has none: what TagLib reads of it still counts.
func Subtitle(path string) []string {
	if !HasItems(path) {
		return nil
	}
	file, err := open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil
	}

	// Only this item is read: the pictures beside it may be large.
	src, out := source{file: file, size: info.Size()}, map[string][]string{}
	err = src.items(0, src.size, itemPath, func(kind string, start, end int64) error {
		if kind != subtitleItem {
			return nil
		}
		return src.item(kind, start, end, out)
	})
	if err != nil {
		return nil
	}
	return out[subtitleItem]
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
