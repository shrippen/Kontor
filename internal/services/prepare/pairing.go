package prepare

import (
	"context"
	"slices"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

var (
	// ErrPairing means a choice of the owner is not for these files or this
	// release: one of them changed since.
	ErrPairing = model.Unavailable("the files or the release changed since you assigned them; assign them again")
	// ErrTwice means two files were given the same track.
	ErrTwice = model.BadInput("a track was chosen for two files")
	// ErrNoTrack means no file was given a track.
	ErrNoTrack = model.BadInput("no file was given a track")
)

// arranging says who assigns the files of an import to its tracks.
type arranging struct {
	releaseID string // "": the album keeps its tags, nothing to assign
	origin    model.ChangeOrigin
	pair      *model.Pairing // the owner's choice, or nil
}

// arranged is the files of an import with the track of each, in the order of
// the release, and the files of the folder that stay.
type arranged struct {
	tracks   []model.Track
	release  []model.ReleaseTrack
	excluded []model.File
}

// arrange assigns the files to the tracks of the release: as the owner chose,
// else as match does.
func (p *Planner) arrange(ctx context.Context, folder string, tracks []model.Track, release []model.ReleaseTrack, by arranging) (arranged, error) {
	out := arranged{tracks: tracks, release: release}
	var order []int
	var err error
	switch {
	case by.pair != nil:
		order, out.excluded, err = p.chosen(folder, tracks, release, *by.pair)
	default:
		if err = checkCount(len(tracks), len(release), by.origin); err == nil && by.releaseID != "" {
			order, err = p.assign(ctx, folder, tracks, release)
		}
	}
	if err != nil || order == nil {
		return out, err
	}
	out.tracks, out.release = pick(tracks, order), present(release, order)
	return out, nil
}

// chosen is the order the owner's choice gives, as match.Assign returns it,
// and the files he left out. It holds only for the very files and release he
// saw.
func (p *Planner) chosen(folder string, tracks []model.Track, release []model.ReleaseTrack, pair model.Pairing) ([]int, []model.File, error) {
	if !slices.EqualFunc(pair.Tracks, pairTracks(release), sameTrack) || len(tracks) != len(pair.Inbox) || len(pair.Chosen) != len(pair.Inbox) {
		return nil, nil, ErrPairing
	}
	choice := map[string]int{}
	sums := map[string]string{}
	for i, file := range pair.Inbox {
		choice[file.Name], sums[file.Name] = pair.Chosen[i], file.Sum
	}

	order := make([]int, len(release))
	for t := range order {
		order[t] = match.NoFile
	}
	var excluded []model.File
	placed := 0
	for f, track := range tracks {
		name := below(folder, track)
		sum, err := scan.SumAt(p.folders, track.Place)
		if err != nil {
			return nil, nil, err
		}
		t, known := choice[name]
		if !known || sum != sums[name] {
			return nil, nil, ErrPairing
		}
		if t == model.NotPart {
			excluded = append(excluded, model.File{Name: name})
			continue
		}
		if t < 0 || t >= len(release) {
			return nil, nil, ErrPairing
		}
		if order[t] != match.NoFile {
			return nil, nil, ErrTwice
		}
		order[t] = f
		placed++
	}
	if placed == 0 {
		return nil, nil, ErrNoTrack
	}
	return order, excluded, nil
}

// below is the name of a file of the folder, e.g. "CD1/01.flac".
func below(folder string, track model.Track) string {
	return strings.TrimPrefix(track.Place.Rel, folder+"/")
}

// pairTracks is what the owner is shown of the tracks of a release.
func pairTracks(release []model.ReleaseTrack) []model.PairTrack {
	out := make([]model.PairTrack, len(release))
	for i, track := range release {
		out[i] = model.PairTrack{
			Disc:      wrkit.Number(track.Tags, model.TagDisc),
			Number:    wrkit.Number(track.Tags, model.TagTrack),
			Title:     wrkit.Get(track.Tags, model.TagTitle),
			Recording: wrkit.Get(track.Tags, model.TagRecordingID),
			Length:    track.Length,
		}
	}
	return out
}

// sameTrack says whether a track is still the one the owner saw; its length
// may be measured anew.
func sameTrack(a, b model.PairTrack) bool {
	return a.Disc == b.Disc && a.Number == b.Number && a.Title == b.Title && a.Recording == b.Recording
}

// Pairing reads what the owner needs to assign the files of an inbox folder
// to the tracks of a release by hand (E-08), with what Kontor is sure of.
func (p *Planner) Pairing(ctx context.Context, folder, releaseID string) (model.Pairing, error) {
	out := model.Pairing{Folder: folder, Release: releaseID}
	found, err := p.album(folder)
	if err != nil {
		return out, &folderError{err}
	}
	match.Order(found.Tracks)
	release, err := p.release(ctx, releaseID, AskKept)
	if err != nil {
		return out, &outsideError{err}
	}
	// Here also with more files than tracks: the sound may tell which do
	// not belong.
	if _, err := match.Assign(found.Tracks, release.Tracks); err != nil && p.Hears() && !IsBootleg(folder) && len(found.Tracks) <= mostPrinted {
		_, _ = p.hear(ctx, folder, found.Tracks) // logged there; only a hint
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}

	if len(release.Tracks) > 0 {
		out.Title = wrkit.Get(release.Tracks[0].Tags, model.TagAlbum)
		out.Artist = wrkit.Get(release.Tracks[0].Tags, model.TagAlbumArtist)
	}
	out.Tracks = pairTracks(release.Tracks)
	proposed := match.Propose(found.Tracks, release.Tracks)
	for i, track := range found.Tracks {
		sum, err := scan.SumAt(p.folders, track.Place)
		if err != nil {
			return out, &folderError{err}
		}
		file := model.PairFile{
			Name: below(folder, track), Codec: track.Audio.Codec, Sum: sum, Title: wrkit.Get(track.Tags, model.TagTitle), Length: track.Length,
			Proposed: model.Unchosen, Heard: match.HeardAs(track, release.Tracks),
		}
		if wrkit.Get(track.Tags, model.TagDisc) != "" {
			file.Disc = wrkit.Number(track.Tags, model.TagDisc)
		}
		if wrkit.Get(track.Tags, model.TagTrack) != "" {
			file.Number = wrkit.Number(track.Tags, model.TagTrack)
		}
		if proposed[i] != match.NoFile {
			file.Proposed = proposed[i]
		}
		out.Inbox = append(out.Inbox, file)
	}
	return out, nil
}
