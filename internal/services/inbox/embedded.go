package inbox

import (
	"bytes"
	"path"
	"slices"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// coverOf says what an import that tidies does about the cover (E-18):
// which new file it writes, if any, and whether the copies lose their
// embedded pictures. They only do when the album keeps its cover: a file
// that comes along, one taken out of the tracks, or the one of the album
// the import joins.
func (s *Service) coverOf(wishes []plan.Wish, come []sideFile, tidy bool, album *joined) ([]plan.Written, model.ImageAction, error) {
	switch {
	case !tidy:
		return nil, model.ImagesKeep, nil
	case hasCover(come) || album.hasCover():
		return nil, model.ImagesDrop, nil
	}
	return s.embedded(wishes)
}

// embedded takes the cover out of the first track that has a picture (the
// wishes are in playing order), its front cover if it names one. The
// copies keep their pictures when there is any other picture: removing it
// would lose it. A cover that is no readable picture changes nothing.
func (s *Service) embedded(wishes []plan.Wish) ([]plan.Written, model.ImageAction, error) {
	var cover []byte
	var ext string
	images := model.ImagesDrop
	for _, wish := range wishes {
		if wish.Track.Pictures == 0 {
			continue
		}
		pictures, err := scan.Pictures(s.folders, wish.Track.Place)
		if err != nil {
			return nil, model.ImagesKeep, err
		}

		if cover == nil {
			cover = frontOf(pictures)
			if ext = scan.PictureExt(cover); ext == "" {
				return nil, model.ImagesKeep, nil
			}
		}
		if len(pictures) != 1 || !bytes.Equal(pictures[0].Data, cover) {
			images = model.ImagesKeep
			break
		}
	}
	if cover == nil {
		return nil, model.ImagesKeep, nil
	}

	file := path.Join(path.Dir(wishes[0].Path), model.CoverStem+ext)
	return []plan.Written{{Path: file, Content: string(cover)}}, images, nil
}

// frontOf is the front cover among the pictures of a track, else the first.
func frontOf(pictures []scan.Picture) []byte {
	if len(pictures) == 0 {
		return nil
	}
	front := slices.IndexFunc(pictures, func(p scan.Picture) bool { return p.Front })
	return pictures[max(front, 0)].Data
}
