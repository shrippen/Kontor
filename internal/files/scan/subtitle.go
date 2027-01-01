package scan

import (
	"errors"

	"go.senan.xyz/taglib"

	"kontor/internal/files/audio"
	"kontor/internal/model"
)

// readTags is taglib.ReadTags, with the subtitle other programs write into an
// item TagLib does not read. A SUBTITLE goes before it. More than audio.MaxTags
// is audio.ErrTags, as are more than TagLib may take memory for, a limit of the
// fork: such a file counts as unreadable.
func readTags(path string) (model.Tags, error) {
	tags, err := taglib.ReadTags(path)
	if errors.Is(err, taglib.ErrMemory) {
		return nil, audio.ErrTags
	}
	if err != nil {
		return nil, err
	}

	old, err := audio.Subtitle(path)
	if err != nil {
		return nil, err
	}
	if len(old) > 0 && len(tags[model.TagSubtitle]) == 0 {
		tags[model.TagSubtitle] = old
	}

	size := 0
	for _, values := range tags {
		for _, value := range values {
			size += len(value)
		}
	}
	if size > audio.MaxTags {
		return nil, audio.ErrTags
	}
	return tags, nil
}
