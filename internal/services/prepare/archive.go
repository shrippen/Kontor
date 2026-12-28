package prepare

import (
	"context"
	"log/slog"
	"path"
	"slices"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Archive has the front cover of a release, else of its group if one is
// named; nil without an error means it has none (drivers/coverart).
type Archive interface {
	Front(ctx context.Context, release, group string) ([]byte, error)
}

// serviceCover keeps that the archive has no cover of a release.
const serviceCover = "coverartarchive front 1"

// archived asks the archive for the cover of exactly the release chosen, for
// an album that would come in without any (#265): no file, no picture to take
// out of the tracks, none in the album it joins. An edition of the same group
// may look different, so the group is never asked. A failure only means no
// cover: it does not hold the import up and is not kept.
func (p *Planner) archived(ctx context.Context, wishes []plan.Wish, come []sideFile, by terms, album *joined) ([]plan.Written, model.ArchiveAnswer, error) {
	id, ok := musicbrainz.ReleaseID(by.releaseID)
	if p.archive == nil || !ok || len(wishes) == 0 || IsBootleg(by.folder) || hasCover(come) || album.hasCover() {
		return nil, "", nil
	}
	// Without tidy the pictures stay in the tracks: the album has its cover.
	if !by.tidy && slices.ContainsFunc(wishes, func(w plan.Wish) bool { return w.Track.Pictures > 0 }) {
		return nil, "", nil
	}

	// Only "nothing there" is kept: a picture is too big for the memory.
	misses := p.memory
	misses.found = 0
	data, found, err := recall(ctx, misses, question{service: serviceCover, request: id, fresh: by.fresh}, func() ([]byte, bool, error) {
		data, err := p.archive.Front(ctx, id, "")
		return data, data != nil, err
	})
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if err != nil {
		slog.Warn("importing without a cover", "release", id, "err", err)
		return nil, model.ArchiveFailed, nil
	}
	if !found {
		return nil, model.ArchiveNone, nil
	}

	// The same limits as for a cover taken out of the tracks.
	ext := scan.PictureExt(data)
	if ext == "" {
		slog.Warn("importing without a cover", "release", id, "err", "unusable picture")
		return nil, model.ArchiveFailed, nil
	}
	file := path.Join(path.Dir(wishes[0].Path), model.CoverStem+ext)
	if !album.takes(file) { // a broken file of the album has the name
		return nil, "", nil
	}
	return []plan.Written{{Path: file, Content: string(data)}}, model.ArchiveFound, nil
}
