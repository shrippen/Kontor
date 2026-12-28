package prepare

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

var (
	// ErrOtherRelease means the album to complete is not tagged as the
	// release of the import.
	ErrOtherRelease = errors.New("the album in the library is not of this release")
	// ErrNumbers means the tracks of the album to complete cannot be told
	// apart by disc and track number.
	ErrNumbers = errors.New("the album in the library has tracks without a number of their own")
	// ErrUnlike means the tracks of the album to complete contradict the
	// release or fit several of its tracks, so what it lacks cannot be told.
	ErrUnlike = errors.New("the tracks of the album in the library cannot be told apart by the release")
	// ErrNothingLacks means the album has every track of the folder.
	ErrNothingLacks = errors.New("nothing to add: the album in the library has these tracks")
	// ErrElsewhere means the folder rules put the new tracks into another
	// folder than the album's.
	ErrElsewhere = errors.New("the new tracks would not go into the album's folder")
)

// joined is the album of the library an import adds tracks to. A nil one
// stands for an import that makes its own folder.
type joined struct {
	audio   []string      // names of its audio files
	names   []string      // of all its files, below its folder
	there   []model.Track // tracks of the inbox folder it has already
	covered bool          // it has a cover file
	// pictured: without a cover file, a track of it has a usable picture inside.
	pictured bool
}

// position is where a track lies on a release.
type position struct{ disc, number int }

// discsOf is the number of the last disc of a release.
func discsOf(release []model.ReleaseTrack) int {
	discs := 1
	for _, track := range release {
		discs = max(discs, wrkit.Number(track.Tags, model.TagDisc))
	}
	return discs
}

// joining is join for an import with PreviewJoin; any other keeps all
// wishes and has no album. It passes a failure to make the wishes on.
func (p *Planner) joining(mode PreviewMode, old, releaseID string, release []model.ReleaseTrack, wishes []plan.Wish, err error) (*joined, []plan.Wish, error) {
	if err != nil || mode != PreviewJoin {
		return nil, wishes, err
	}
	return p.join(old, releaseID, release, wishes)
}

// namesAsThere gives a release to join the names the album in old has for its
// artists, as some rule writes them: its new tracks then lie and read like the
// others, e.g. "久石譲" though imports write "Joe Hisaishi". A folder that
// cannot be read is for join to report.
func (p *Planner) namesAsThere(mode PreviewMode, old string, release model.Release) model.Release {
	if mode != PreviewJoin {
		return release
	}
	found, err := scan.Here(p.folders, model.Place{Root: model.RootLibrary, Rel: old})
	if err != nil || len(found.Tracks) == 0 {
		return release
	}
	return wrkit.NamedAsThere(release, wrkit.Get(found.Tracks[0].Tags, model.TagAlbumArtist), p.rules.Names)
}

// placed adds to an import what it does with the album in old.
func (p *Planner) placed(ctx context.Context, planned model.Change, mode PreviewMode, old string, album *joined) (model.Change, error) {
	if album != nil {
		planned.Joins = album.audio
	}
	if mode != PreviewReplace {
		return planned, nil
	}
	return p.replacing(ctx, planned, old)
}

// join reads the album in folder from its files and keeps the wishes for
// the tracks it lacks:
//
//	album 1 2 _ 4, inbox 1 2 3 4 -> wish 3; 1, 2 and 4 stay in the inbox
func (p *Planner) join(folder, releaseID string, release []model.ReleaseTrack, wishes []plan.Wish) (*joined, []plan.Wish, error) {
	place := model.Place{Root: model.RootLibrary, Rel: folder}
	found, err := scan.Here(p.folders, place)
	if err != nil {
		return nil, nil, err
	}
	names, err := scan.Names(p.folders, place)
	if err != nil {
		return nil, nil, err
	}

	album := &joined{names: names}
	if album.covered, err = p.coverIn(folder, names); err != nil {
		return nil, nil, err
	}
	if !album.covered {
		if album.pictured, err = p.pictureIn(found.Tracks); err != nil {
			return nil, nil, err
		}
	}
	have, err := album.positions(found.Tracks, releaseID, discsOf(release))
	if err != nil {
		return nil, nil, err
	}
	// The numbers count only if no title or length speaks against them: disc
	// 2 may go on counting from disc 1, or a gap may be numbered away.
	if _, err := match.Assign(found.Tracks, release); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrUnlike, err)
	}

	var lacking []plan.Wish
	for _, wish := range wishes {
		tags := plan.Merge(wish.Track.Tags, wish.Tags)
		at := position{wrkit.Number(tags, model.TagDisc), wrkit.Number(tags, model.TagTrack)}
		if have[at] {
			album.there = append(album.there, wish.Track)
			continue
		}
		if path.Dir(wish.Path) != folder {
			return nil, nil, fmt.Errorf("%w: the album lies in %s, the rules give %s", ErrElsewhere, folder, path.Dir(wish.Path))
		}
		lacking = append(lacking, wish)
	}
	if len(lacking) == 0 {
		return nil, nil, fmt.Errorf("%w: %s", ErrNothingLacks, folder)
	}
	return album, lacking, nil
}

// coverIn says whether an album has a cover: a readable picture in its own
// folder with a name Navidrome takes for one (A-15), not only cover.*.
func (p *Planner) coverIn(folder string, names []string) (bool, error) {
	for _, name := range names {
		if strings.Contains(name, "/") || model.CoverRank(name) < 0 {
			continue
		}
		ok, err := scan.Readable(p.folders, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, name)})
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// pictureIn says whether a track has a picture inside that can be a cover, as
// the maintenance counts one.
func (p *Planner) pictureIn(tracks []model.Track) (bool, error) {
	for _, track := range tracks {
		if track.Pictures == 0 {
			continue
		}
		pictures, err := scan.Pictures(p.folders, track.Place)
		if err != nil || scan.PictureExt(scan.Front(pictures)) != "" {
			return err == nil, err
		}
	}
	return false, nil
}

// positions notes the audio files of the album and returns where its
// tracks lie. It guesses nothing: each needs the release's ID and a number
// no other has, on a release of several discs also its disc.
func (j *joined) positions(tracks []model.Track, release string, discs int) (map[position]bool, error) {
	have := map[position]bool{}
	for _, track := range tracks {
		name := path.Base(track.Place.Rel)
		j.audio = append(j.audio, name)
		if track.Problem != "" {
			return nil, fmt.Errorf("%s: %s", track.Place, track.Problem)
		}
		if wrkit.Get(track.Tags, model.TagReleaseID) != release {
			return nil, fmt.Errorf("%w: %s", ErrOtherRelease, track.Place)
		}

		at := position{wrkit.Number(track.Tags, model.TagDisc), wrkit.Number(track.Tags, model.TagTrack)}
		noDisc := discs > 1 && wrkit.Get(track.Tags, model.TagDisc) == ""
		if at.number <= 0 || noDisc || have[at] {
			return nil, fmt.Errorf("%w: %s", ErrNumbers, track.Place)
		}
		have[at] = true
	}
	return have, nil
}

// gains: a part of an album gets no values of the album (E-17).
func (j *joined) gains() plan.Gains {
	if j == nil {
		return plan.AlbumGains
	}
	return plan.TrackGains
}

// hasCover says whether the album joined has a cover file already.
func (j *joined) hasCover() bool { return j != nil && j.covered }

// hasPicture says whether the album joined shows a cover out of its tracks.
func (j *joined) hasPicture() bool { return j != nil && j.pictured }

// takes says whether a new file may go to rel, in the album's folder: no
// file there has its name in any spelling, and a cover only if the album
// has none.
func (j *joined) takes(rel string) bool {
	if j == nil {
		return true
	}
	if j.covered && model.IsCover(rel) {
		return false
	}
	for _, name := range j.names {
		if strings.EqualFold(name, path.Base(rel)) {
			return false
		}
	}
	return true
}

// sifted splits the files that would come along into those the album takes
// and those that stay in the inbox.
func (j *joined) sifted(come []sideFile) (taken []sideFile, left []model.File) {
	for _, side := range come {
		if !j.takes(side.to) {
			left = append(left, side.file)
			continue
		}
		taken = append(taken, side)
	}
	return taken, left
}

// staying is the tracks of the inbox folder the album has already.
func (j *joined) staying(folder string) []model.File {
	if j == nil {
		return nil
	}
	out := make([]model.File, 0, len(j.there))
	for _, track := range j.there {
		out = append(out, model.File{Name: strings.TrimPrefix(track.Place.Rel, folder+"/")})
	}
	return out
}
