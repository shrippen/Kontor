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
	done := 0
	for _, group := range groups {
		albums, err := s.measureGroup(ctx, group)
		if ctx.Err() != nil {
			return nil // stopped
		}
		if err != nil {
			return s.endLoud(err)
		}
		s.noteLoud(func(run *LoudRun) {
			for i, album := range albums {
				album.Folder, album.Title = run.Albums[done+i].Folder, run.Albums[done+i].Title
				run.Albums[done+i] = album
			}
		})
		done += len(albums)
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
	// A part that cannot be written leaves the others without the value too.
	if !s.planParts(parts, out, doubt) && doubt == checks.NoDoubt && len(parts) > 1 {
		s.planParts(parts, out, checks.DoubtUnread)
	}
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
	case group.Odd:
		return checks.DoubtUnclear, nil
	}
	return checks.Whole(entries), nil
}

// planParts plans the edit of each part from the values of all, and says
// whether each could be planned.
func (s *Service) planParts(parts []part, out []LoudAlbum, doubt checks.Doubt) bool {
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

	all, next := true, 0
	for i, p := range parts {
		out[i].State, out[i].Change, out[i].Failed = LoudSame, 0, p.err
		out[i].Only, out[i].whole = doubt, ""
		if doubt == checks.NoDoubt && len(parts) > 1 {
			out[i].whole = parts[0].entry.Album.Folder
		}
		if p.err == nil {
			own := tags[next : next+len(p.entry.Tracks)]
			next += len(p.entry.Tracks)
			out[i].Change, out[i].Failed = s.planLoud(p.entry, own)
		}
		switch {
		case out[i].Failed != nil:
			out[i].State, all = LoudFailed, false
		case out[i].Change != 0:
			out[i].State = LoudReady
		}
	}
	return all
}

// planLoud stores the preview of an album's values; 0 when it has them.
func (s *Service) planLoud(entry model.Entry, values []model.Tags) (int64, error) {
	var wishes []plan.Wish
	for i, tags := range values {
		track := entry.Tracks[i].Track
		tags = s.loud.rules.Only(track.Tags, tags)
		if len(tags) == 0 {
			continue
		}
		sum, err := scan.SumAt(s.folders, track.Place)
		if err != nil {
			return 0, err
		}
		wishes = append(wishes, plan.Wish{Track: track, Sum: sum, Tags: tags})
	}
	planned, err := plan.Edit(titleOf(entry.Album), entry.Album.Folder, wishes, time.Now())
	if errors.Is(err, plan.ErrSame) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	stored, err := s.edits.changes.Preview(planned, model.OriginOwner)
	return stored.ID, err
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
