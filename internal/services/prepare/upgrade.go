package prepare

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Spectrum tells where the sound of a file of this rate and length stops in the
// highs; all 0 when it cannot.
type Spectrum interface {
	Cutoff(ctx context.Context, file string, rate int, length time.Duration) (model.Cutoff, error)
}

// Judge is what is known about two copies of an album. cmd/kontor hands it in,
// as this service may not use checks.
type Judge struct {
	// Measurable says whether a file of this codec and rate is measured.
	Measurable func(codec string, rate int) bool
	// Shortfalls says why next is not proven better and whole than old.
	Shortfalls func(old, next model.AlbumCopy) []model.Doubt
}

// UseJudge has replacements judged; without it none counts as proven.
func (p *Planner) UseJudge(judge Judge) { p.judge = judge }

// UseSpectrum lets a replacement be checked for files made from lossy ones.
func (p *Planner) UseSpectrum(spectrum Spectrum) { p.spectrum = spectrum }

// doubtsOf is why the wishes of an inbox folder are not proven to be a better
// and whole copy of the album in old (Z-11).
func (p *Planner) doubtsOf(ctx context.Context, folder, old string, wishes []plan.Wish) ([]model.Doubt, error) {
	if p.judge.Shortfalls == nil {
		return []model.Doubt{{Kind: model.DoubtUnmeasured}}, nil
	}
	there, err := scan.Folder(p.folders, model.Place{Root: model.RootLibrary, Rel: old})
	if err != nil {
		return nil, err
	}
	cuts, err := p.albums.Cutoffs(model.CutRule{}, model.CutAll)
	if err != nil {
		return nil, err
	}

	next := model.AlbumCopy{}
	for _, wish := range wishes {
		track := wish.Track
		track.Tags = plan.Merge(track.Tags, wish.Tags)
		next.Tracks = append(next.Tracks, track)
	}
	broken, err := p.damagedOf(ctx, folder, next.Tracks)
	if err != nil {
		return nil, err
	}
	if next.Cuts, next.Unmeasured, err = p.measuredOf(ctx, next.Tracks); err != nil {
		return nil, err
	}
	out := p.judge.Shortfalls(model.AlbumCopy{Tracks: there.Tracks, Cuts: cuts[old].Cuts}, next)
	return slices.Concat(out, broken), nil
}

// damagedOf are the files to come in that are not whole.
func (p *Planner) damagedOf(ctx context.Context, folder string, come []model.Track) (out []model.Doubt, err error) {
	found, err := scan.Damaged(ctx, p.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return nil, err
	}
	for _, file := range found {
		of := func(t model.Track) bool { return below(folder, t) == file.File }
		if slices.ContainsFunc(come, of) {
			out = append(out, model.Doubt{Kind: model.DoubtDamaged, Name: file.File})
		}
	}
	return out, nil
}

// measuredOf measures the highs of the files to come in that claim to keep all
// of the sound; failed says that one could not be.
func (p *Planner) measuredOf(ctx context.Context, come []model.Track) (cuts []model.Cutoff, failed bool, err error) {
	for _, track := range come {
		if p.spectrum == nil || !p.judge.Measurable(track.Audio.Codec, track.Audio.SampleRate) {
			continue
		}
		path, err := p.folders.Abs(track.Place)
		if err != nil {
			return nil, false, err
		}
		found, err := p.spectrum.Cutoff(ctx, path, track.Audio.SampleRate, track.Length)
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if err != nil && !errors.Is(err, ffmpeg.ErrPartial) {
			slog.Warn("measure the highs", "file", track.Place, "err", err)
			failed = true
			continue
		}
		cuts = append(cuts, found)
	}
	return cuts, failed, nil
}
