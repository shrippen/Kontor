package scan

import (
	"go.senan.xyz/taglib"

	"kontor/internal/files/audio"
	"kontor/internal/model"
)

// readTags is taglib.ReadTags, with the subtitle other programs write into an
// item TagLib does not read. A SUBTITLE goes before it.
func readTags(path string) (model.Tags, error) {
	tags, err := taglib.ReadTags(path)
	if err != nil || len(tags[model.TagSubtitle]) > 0 {
		return tags, err
	}
	if old := audio.Subtitle(path); len(old) > 0 {
		tags[model.TagSubtitle] = old
	}
	return tags, nil
}
