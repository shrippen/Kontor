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

// UseEars lets a replacement listen to the end of an MP3 of the old album that
// does not say how long it is.
func (p *Planner) UseEars(ears scan.Ears) { p.ears = ears }

// UseSpectrum lets a replacement be checked for files made from lossy ones.
func (p *Planner) UseSpectrum(spectrum Spectrum) { p.spectrum = spectrum }

// doubtsOf is why the wishes of an inbox folder are not proven to be a better
// and whole copy of the album in old (Z-12).
func (p *Planner) doubtsOf(ctx context.Context, folder, old string, wishes []plan.Wish) ([]model.Doubt, error) {
	if p.judge.Shortfalls == nil {
		return []model.Doubt{{Kind: model.DoubtUnmeasured, Name: folder}}, nil
	}
	there, err := p.oldOf(ctx, old)
	if err != nil {
		return nil, err
	}

	next := model.AlbumCopy{}
	for _, wish := range wishes {
		track := wish.Track
		track.Tags = plan.Merge(track.Tags, wish.Tags)
		// As the old one is: a count beside a guess would not match.
		if err := scan.Recount(p.folders, &track); err != nil {
			return nil, err
		}
		next.Tracks = append(next.Tracks, track)
	}
	broken, err := p.damagedOf(ctx, folder, next.Tracks)
	if err != nil {
		return nil, err
	}
	if next.Cuts, next.Quiet, err = p.measuredOf(ctx, wishes, next.Tracks); err != nil {
		return nil, err
	}
	out := p.judge.Shortfalls(there, next)
	return slices.Concat(out, broken), nil
}

// oldOf is the album that would go: what cannot be read or is not whole has a
// Problem, judged as the damage check does, and a suspicion the owner hid is
// left out.
func (p *Planner) oldOf(ctx context.Context, folder string) (model.AlbumCopy, error) {
	found, err := scan.AsFound(p.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return model.AlbumCopy{}, err
	}
	frayed := make([]bool, len(found.Tracks))
	for i, track := range found.Tracks {
		if ctx.Err() != nil {
			return model.AlbumCopy{}, ctx.Err()
		}
		if track.Problem != "" {
			continue
		}
		// A file nobody can open is Unread beside its error.
		what, _, err := scan.CheckByEar(ctx, p.folders, track.Place, p.ears)
		if what == model.Whole && err != nil {
			return model.AlbumCopy{}, err
		}
		if errors.Is(err, scan.ErrUnheard) {
			slog.Warn("listen to the end of a file", "file", track.Place, "err", err)
		}
		// A frayed one keeps its length, which pairs it.
		frayed[i] = what == model.Frayed
		if what != model.Whole && !frayed[i] {
			found.Tracks[i].Problem = string(what)
		}
		if what == model.Unread {
			continue
		}
		if err := scan.Recount(p.folders, &found.Tracks[i]); err != nil {
			return model.AlbumCopy{}, err
		}
	}

	out := model.AlbumCopy{Tracks: found.Tracks, Frayed: frayed}
	cuts, err := p.albums.CutoffsOf(folder)
	if !cuts.Hidden {
		out.Cuts = cuts.Cuts
	}
	return out, err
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
// of the sound, a few at once; cuts stand as come does, empty where nothing
// was measured. quiet are those with too little sound to tell.
func (p *Planner) measuredOf(ctx context.Context, wishes []plan.Wish, come []model.Track) (cuts []model.Cutoff, quiet []bool, err error) {
	cuts, quiet = make([]model.Cutoff, len(come)), make([]bool, len(come))
	err = p.each(ctx, wishes, func(ctx context.Context, i int, file string) error {
		track := come[i]
		if p.spectrum == nil || !p.judge.Measurable(track.Audio.Codec, track.Audio.SampleRate) {
			return nil
		}
		found, err := p.spectrum.Cutoff(ctx, file, track.Audio.SampleRate, track.Length)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !errors.Is(err, ffmpeg.ErrPartial) {
			slog.Warn("measure the highs", "file", track.Place, "err", err)
			return nil
		}
		cuts[i], quiet[i] = found, err == nil && found.Hz == 0
		return nil
	})
	return cuts, quiet, err
}
