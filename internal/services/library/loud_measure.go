package library

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// part is one folder of an album as heard.
type part struct {
	entry    model.Entry
	measured []model.Loudness // by track
	err      error            // why it could not be heard
}

// measureAll measures one album after the other. Only a failure of ffmpeg
// itself ends the run; what is wrong with an album stays with that album.
func (s *Service) measureAll(ctx context.Context, groups []checks.Parts) error {
	for _, group := range groups {
		albums, err := s.measureGroup(ctx, group)
		if ctx.Err() != nil {
			return ctx.Err() // stopped; kept if the program ends
		}
		if err != nil {
			return s.endLoud(err)
		}
		s.noteLoud(func(run *LoudRun) {
			at := slices.IndexFunc(run.Albums, func(a LoudAlbum) bool { return a.State == LoudWaiting })
			for i, album := range albums {
				album.Folder, album.Title = run.Albums[at+i].Folder, run.Albums[at+i].Title
				run.Albums[at+i] = album
			}
			run.left, run.unheard = run.left[1:], run.Total-run.Done
		})
	}
	return nil
}

func (s *Service) endLoud(err error) error {
	s.noteLoud(func(run *LoudRun) { run.Err = err })
	return err
}

// meterError is a failure of the program, not of a file.
type meterError struct{ err error }

func (e *meterError) Error() string { return e.err.Error() }
func (e *meterError) Unwrap() error { return e.err }

// measureGroup plans the tag edits that give the parts of an album their
// values. An error ends the run.
func (s *Service) measureGroup(ctx context.Context, group checks.Parts) ([]LoudAlbum, error) {
	out := make([]LoudAlbum, len(group.Folders))
	parts := make([]part, len(group.Folders))
	for i, folder := range group.Folders {
		out[i] = LoudAlbum{State: LoudSame}
		parts[i] = s.hear(ctx, folder, &out[i])
		var broken *meterError
		if errors.As(parts[i].err, &broken) || ctx.Err() != nil {
			return nil, parts[i].err
		}
	}

	doubt, err := s.doubtOf(group, parts)
	if err != nil {
		return nil, err
	}
	s.planParts(parts, out, doubt)
	return out, nil
}

// hear reads and measures one folder, and keeps which of its files can get no
// value.
func (s *Service) hear(ctx context.Context, folder string, album *LoudAlbum) part {
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return part{err: err}
	}
	out := part{entry: checks.Entry(found)}

	why := make([]model.NoValue, len(out.entry.Tracks))
	for i, row := range out.entry.Tracks {
		measured, err := s.measure(ctx, row.Track)
		if err != nil {
			return part{err: err}
		}
		out.measured = append(out.measured, measured)
		switch {
		case measured.Unknown:
			why[i] = model.ValueUnread
			album.Unread = append(album.Unread, row.Name)
		case measured.Blocks == 0:
			why[i] = model.ValueSilent
		}
		s.noteLoud(func(run *LoudRun) { run.Done++ })
	}
	out.err = s.albums.SetNoLoudness(folder, out.entry.Tracks, why)
	return out
}

// doubtOf says why the album in these parts gets no value of its own.
func (s *Service) doubtOf(group checks.Parts, parts []part) (checks.Doubt, error) {
	entries := make([]model.Entry, 0, len(parts))
	for _, p := range parts {
		if p.err != nil || slices.ContainsFunc(p.measured, func(m model.Loudness) bool { return m.Unknown }) {
			return checks.DoubtUnread, nil
		}
		entries = append(entries, p.entry)
	}
	shut, err := s.albums.Shut()
	if err != nil {
		return "", err
	}
	discs := checks.DiscsOf(shut)
	switch {
	case slices.ContainsFunc(group.Folders, discs.May):
		return checks.DoubtMissing, nil
	case group.Unclear(entries):
		return checks.DoubtUnclear, nil
	}
	return checks.Whole(entries), nil
}

// draft is the edit of one part, not stored yet; no steps when its tags are
// right.
type draft struct {
	change model.Change
	err    error
}

// planParts plans and stores the edit of each part.
func (s *Service) planParts(parts []part, out []LoudAlbum, doubt checks.Doubt) {
	together := doubt == checks.NoDoubt && len(parts) > 1
	drafts := s.draftParts(parts, doubt)
	// A part that cannot be written leaves the others without the value too.
	// Told before the first preview is stored: none with the value may stay.
	if together && slices.ContainsFunc(drafts, s.unfit) {
		doubt, together = checks.DoubtUnread, false
		drafts = s.draftParts(parts, doubt)
	}

	for i := range parts {
		out[i].State, out[i].Change, out[i].Failed = LoudSame, 0, drafts[i].err
		out[i].Only, out[i].whole = doubt, ""
		if together {
			out[i].whole = parts[0].entry.Album.Folder
		}
		if drafts[i].err == nil && len(drafts[i].change.Steps) > 0 {
			stored, err := s.edits.changes.Preview(drafts[i].change, model.OriginOwner)
			out[i].Change, out[i].Failed = stored.ID, err
		}
		switch {
		case out[i].Failed != nil:
			out[i].State = LoudFailed
		case out[i].Change != 0:
			out[i].State = LoudReady
		}
	}
}

// draftParts is the edit of each part with the values of all.
func (s *Service) draftParts(parts []part, doubt checks.Doubt) []draft {
	var tracks []model.Track
	var measured []model.Loudness
	for _, p := range parts {
		if p.err != nil {
			continue
		}
		for _, row := range p.entry.Tracks {
			tracks = append(tracks, row.Track)
		}
		measured = append(measured, p.measured...)
	}
	gains := plan.AlbumGains
	if doubt != checks.NoDoubt {
		gains = plan.KeepAlbum
	}
	tags := plan.Loudness(tracks, measured, s.loud.target, gains)

	out, next := make([]draft, len(parts)), 0
	for i, p := range parts {
		if p.err != nil {
			out[i].err = p.err
			continue
		}
		own := tags[next : next+len(p.entry.Tracks)]
		next += len(p.entry.Tracks)
		out[i].change, out[i].err = s.draftLoud(p.entry, own)
	}
	return out
}

// unfit says whether a draft could not be previewed.
func (s *Service) unfit(d draft) bool {
	return d.err != nil || len(d.change.Steps) > 0 && s.edits.changes.Check(d.change) != nil
}

// draftLoud is the edit that writes an album's values; no steps when it has
// them.
func (s *Service) draftLoud(entry model.Entry, values []model.Tags) (model.Change, error) {
	var wishes []plan.Wish
	for i, tags := range values {
		track := entry.Tracks[i].Track
		tags = s.loud.rules.Only(track.Tags, tags)
		if len(tags) == 0 {
			continue
		}
		sum, err := scan.SumAt(s.folders, track.Place)
		if err != nil {
			return model.Change{}, err
		}
		wishes = append(wishes, plan.Wish{Track: track, Sum: sum, Tags: tags})
	}
	planned, err := plan.Edit(titleOf(entry.Album), entry.Album.Folder, wishes, time.Now())
	if errors.Is(err, plan.ErrSame) {
		return model.Change{}, nil
	}
	return planned, err
}

// measure tells the loudness of a track; Unknown for one that cannot be read.
func (s *Service) measure(ctx context.Context, track model.Track) (model.Loudness, error) {
	if track.Problem != "" {
		return model.Loudness{Unknown: true}, nil
	}
	file, err := s.folders.Abs(track.Place)
	if err != nil {
		return model.Loudness{}, err
	}
	measured, err := s.loud.meter.Measure(ctx, file)
	if err != nil {
		return model.Loudness{}, &meterError{fmt.Errorf("listen to %s: %w", track.Place, err)}
	}
	return measured, nil
}

// loudless are the folders of the albums that lack values they can get.
func (s *Service) loudless() ([]string, error) {
	folders, err := s.albums.Loudless()
	if err != nil {
		return nil, err
	}
	none, err := s.albums.NoLoudness()
	if err != nil || len(none) == 0 {
		return folders, err
	}
	all, err := s.albums.Folders()
	if err != nil {
		return nil, err
	}

	// Only the albums with such a file are judged again, from their tags.
	want := map[string]checks.Values{}
	for _, group := range checks.Together(all) {
		if !slices.ContainsFunc(group.Folders, func(f string) bool { return none[f] != nil }) {
			continue
		}
		values := checks.WithAlbum
		for _, folder := range group.Folders {
			for _, why := range none[folder] {
				if why == model.ValueUnread {
					values = checks.TrackOnly
				}
			}
		}
		for _, folder := range group.Folders {
			want[folder] = values
		}
	}

	out := make([]string, 0, len(folders))
	for _, folder := range folders {
		values, again := want[folder]
		if again {
			entry, err := s.albums.Entry(folder)
			if err != nil {
				return nil, err
			}
			if !checks.Lacks(entry.Tracks, none[folder], values) {
				continue
			}
		}
		out = append(out, folder)
	}
	return out, nil
}
