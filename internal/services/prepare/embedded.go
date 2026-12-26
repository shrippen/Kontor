package prepare

import (
	"bytes"
	"errors"
	"path"
	"path/filepath"
	"slices"

	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// coverOf says what an import that tidies does about the cover (E-18):
// which new file it writes, if any, and whether the copies lose their
// embedded pictures. They only do when the album keeps its cover: a file
// that comes along, one taken out of the tracks, or the one of the album
// the import joins.
func (p *Planner) coverOf(wishes []plan.Wish, come []sideFile, tidy bool, album *joined) ([]plan.Written, model.ImageAction, error) {
	switch {
	case !tidy:
		return nil, model.ImagesKeep, nil
	case hasCover(come) || album.hasCover():
		return nil, model.ImagesDrop, nil
	}
	return p.embedded(wishes)
}

// embedded takes the cover out of the first track that has a picture (the
// wishes are in playing order), its front cover if it names one. The
// copies keep their pictures when there is any other picture: removing it
// would lose it. A cover that is no readable picture changes nothing.
func (p *Planner) embedded(wishes []plan.Wish) ([]plan.Written, model.ImageAction, error) {
	var cover []byte
	var ext string
	images := model.ImagesDrop
	for _, wish := range wishes {
		if wish.Track.Pictures == 0 {
			continue
		}
		pictures, err := scan.Pictures(p.folders, wish.Track.Place)
		if err != nil {
			return nil, model.ImagesKeep, err
		}

		if cover == nil {
			cover = scan.Front(pictures)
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

// CoverAmong is the small copy of the picture an import of the folder would
// take as its cover: a file that comes along (bestCover), else one of a
// track. A broken one is passed by; none gives the zero Cover. The error
// says that something could not be read, so the answer may not be the last.
func (p *Planner) CoverAmong(folder string) (model.Cover, error) {
	found, incomplete := scan.Folder(p.folders, model.Place{Root: model.RootInbox, Rel: folder})
	match.Order(found.Tracks)

	dirs := map[string]bool{".": true}
	var pictured []model.Place
	for _, track := range found.Tracks {
		name, err := filepath.Rel(filepath.FromSlash(folder), filepath.FromSlash(track.Place.Rel))
		if err != nil {
			continue
		}
		dirs[path.Dir(filepath.ToSlash(name))] = true
		if track.Pictures > 0 {
			pictured = append(pictured, track.Place)
		}
	}

	var failed error
	others := slices.Clone(found.Others)
	for {
		file, ok := bestCover(others, dirs)
		if !ok {
			break
		}
		cover, err := scan.SmallCover(p.folders, model.Place{Root: model.RootInbox, Rel: path.Join(folder, filepath.ToSlash(file.Name))})
		failed = errors.Join(failed, err)
		if cover.Thumb != nil {
			return cover, failed
		}
		others = slices.DeleteFunc(others, func(other model.File) bool { return other.Name == file.Name })
	}

	// Only the first track with a picture, as the library does: a folder of
	// broken ones is not read through.
	if len(pictured) == 0 {
		return model.Cover{}, errors.Join(incomplete, failed)
	}
	cover, err := scan.SmallCover(p.folders, pictured[0])
	return cover, errors.Join(incomplete, failed, err)
}
