// Package inbox takes folders from the inbox into the library.
package inbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/wrkit"
)

// errCount means the folder has more tracks than the release.
var errCount = errors.New("number of tracks differs")

// errLacking means the folder lacks tracks of the release; only the
// owner may import such an album (E-09).
var errLacking = errors.New("tracks lack")

// errEmpty means the folder holds no audio file.
var errEmpty = errors.New("no audio files")

// folderError is a search that failed on the folder itself (no audio, a
// file not readable), not on MusicBrainz: it fails again until the folder
// changes.
type folderError struct{ err error }

func (e *folderError) Error() string { return e.err.Error() }
func (e *folderError) Unwrap() error { return e.err }

// outsideError is a failure that says nothing about the folder (MusicBrainz
// busy, the network gone, ffmpeg killed): trying later may work.
type outsideError struct{ err error }

func (e *outsideError) Error() string { return e.err.Error() }
func (e *outsideError) Unwrap() error { return e.err }

// Service previews imports.
type Service struct {
	folders   files.Folders
	mb        *musicbrainz.Client
	lyrics    Lyrics  // nil: no lyrics are asked for
	meter     Meter   // nil: no loudness tags
	tempo     Tempo   // nil: no BPM
	keys      Keys    // nil: no key
	genres    Genres  // nil: no genres are asked for
	prints    *prints // nil: no fingerprints are taken
	memory    memory  // what mb, lyrics, genres and fingerprints answered (Remember)
	changes   *change.Service
	matches   *repos.Matches
	albums    *repos.Albums // the catalogue: what the library holds already (E-10)
	rules     Rules
	queue     *jobs.Queue                // where the owner's requests wait
	onHit     func(model.Hit) error      // nil: hits are told to no one
	storing   sync.Mutex                 // one import at a time, whoever asks
	lanes     atomic.Pointer[model.Shut] // see Shut
	refused   atomic.Pointer[refusal]    // see Refused
	stalled   atomic.Pointer[stall]      // see Stalled
	checked   atomic.Bool                // the library could be written once since the start
	importing atomic.Pointer[string]     // see imported
	misses    misses                     // the folders whose search failed
	bootlegs  bootlegs                   // what the files in bootleg say
	misread   misread                    // the folders whose cover could not be read
	orders    orders                     // what one order for all still has to store
	fulls     atomic.Int64               // see Fulls
}

// Rules are the owner's, from the settings.
type Rules struct {
	Paths *paths.Rules
	Tags  plan.TagRules
	Sure  int             // match in percent from which an album is sure (E-05)
	Again []time.Duration // the waits between the searches of prepare; the last one repeats (W-01)
	Tidy  bool            // clean the copies on import (E-18)
	// Quiet is how long nothing may have been written to a folder before
	// it is searched (E-06): a copy still running would give a wrong match.
	Quiet time.Duration
	// Target is the loudness ReplayGain leads to, in LUFS (E-17).
	Target float64
	// Names is the name artists get whose name is in another script; none:
	// the original.
	Names model.ArtistNames
	// Books are the inbox folders of the libraries of audiobooks, such as
	// "auto/Audiobooks": what lies there is no music.
	Books []string
}

// New returns the service.
func New(folders files.Folders, mb *musicbrainz.Client, lyrics Lyrics, changes *change.Service, matches *repos.Matches, albums *repos.Albums, rules Rules, queue *jobs.Queue) *Service {
	return &Service{folders: folders, mb: mb, lyrics: lyrics, changes: changes, matches: matches, albums: albums, rules: rules, queue: queue}
}

// Preview is what an import would do.
type Preview struct {
	Change model.Change
	Others []model.File // files in the folder that would not come along
	// Existing is the library folder that holds the release already (E-10), or "".
	Existing string
}

// Preview plans the import of an inbox folder as a MusicBrainz release.
// Without a release the album keeps the tags it has. origin says who asked.
func (s *Service) Preview(ctx context.Context, folder, releaseID string, origin model.ChangeOrigin) (Preview, error) {
	return s.preview(ctx, folder, releaseID, origin, PreviewAdd, "")
}

// preview is Preview that also says what to do with the album of the
// library that is there already; old is its folder: with PreviewReplace it
// goes to the trash, with PreviewJoin it takes the tracks it lacks.
func (s *Service) preview(ctx context.Context, folder, releaseID string, origin model.ChangeOrigin, mode PreviewMode, old string) (Preview, error) {
	found, err := s.album(folder)
	if err != nil {
		return Preview{}, err
	}
	match.Order(found.Tracks)

	fresh := freshFor(origin, releaseID)
	release, err := s.proposal(ctx, folder, found, releaseID, fresh)
	if err != nil {
		return Preview{}, &outsideError{err}
	}
	if err := checkCount(len(found.Tracks), len(release.Tracks), origin); err != nil {
		return Preview{}, err
	}
	release = s.namesAsThere(mode, old, release)

	whole := release.Tracks

	// Without a release each file keeps its own tags: nothing to assign.
	if releaseID != "" {
		order, err := match.Assign(found.Tracks, release.Tracks)
		if err != nil {
			return Preview{}, err
		}
		found.Tracks, release.Tracks = pick(found.Tracks, order), present(release.Tracks, order)
	}

	tidy := s.rules.Tidy && !(releaseID == "" && isBootleg(folder))
	wishes, err := s.wishesOf(ctx, found.Tracks, release.Tracks, terms{folder, releaseID, tidy, fresh})
	album, wishes, err := s.joining(mode, old, releaseID, whole, wishes, err)
	if err != nil {
		return Preview{}, err
	}
	if err := s.listen(ctx, wishes, album.gains()); err != nil {
		return Preview{}, err
	}

	come, sides, left, err := s.along(wishes, found.Others, folder, album)
	if err != nil {
		return Preview{}, err
	}

	written, images, err := s.newFiles(ctx, wishes, come, tidy, fresh, album)
	if err != nil {
		return Preview{}, err
	}

	planned, err := plan.Import(filepath.Base(folder), wishes, sides, written, images)
	if err != nil {
		return Preview{}, err
	}
	if planned, err = s.placed(ctx, planned, mode, old, album); err != nil {
		return Preview{}, err
	}
	planned = plan.Clear(planned, filepath.ToSlash(folder), time.Now())
	return s.keep(planned, origin, wishes, append(left, album.staying(folder)...))
}

// album reads an inbox folder that holds music.
func (s *Service) album(folder string) (model.Folder, error) {
	if s.rules.touchBooks(folder) {
		return model.Folder{}, fmt.Errorf("%w: %s", errBooks, folder)
	}
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err == nil && len(found.Tracks) == 0 {
		err = fmt.Errorf("%w: %s", errEmpty, folder)
	}
	return found, err
}

// newFiles is the files an import writes itself (the cover taken out of
// the tracks, lyrics), and what its copies do with embedded pictures.
// album is the one the import joins, else nil: none takes the place of a
// file there.
func (s *Service) newFiles(ctx context.Context, wishes []plan.Wish, come []sideFile, tidy bool, fresh freshness, album *joined) ([]plan.Written, model.ImageAction, error) {
	cover, images, err := s.coverOf(wishes, come, tidy, album)
	if err != nil {
		return nil, images, err
	}
	lyrics, err := s.lyricsFor(ctx, wishes, come, fresh)
	// The only picture stays in the tracks when a broken file has its name.
	if len(cover) > 0 && !album.takes(cover[0].Path) {
		images = model.ImagesKeep
	}
	written := slices.DeleteFunc(append(cover, lyrics...), func(file plan.Written) bool { return !album.takes(file.Path) })
	return written, images, err
}

// terms say how an import turns proposals into wishes.
type terms struct {
	folder, releaseID string
	tidy              bool
	fresh             freshness
}

// wishesOf is what each track should become, with its path in the library
// and the hash of its file; release holds the tags proposed for each. The
// genres come first: a path rule may name them.
func (s *Service) wishesOf(ctx context.Context, tracks []model.Track, release []model.ReleaseTrack, by terms) ([]plan.Wish, error) {
	wishes := make([]plan.Wish, 0, len(tracks))
	for i, track := range tracks {
		wishes = append(wishes, plan.Wish{Track: track, Tags: s.wanted(track.Tags, release[i].Tags, by.folder, by.releaseID, by.tidy)})
	}
	if err := s.classify(ctx, wishes, by.fresh); err != nil {
		return nil, err
	}

	for i := range wishes {
		track := wishes[i].Track
		path, err := s.rules.Paths.Track(plan.Merge(track.Tags, wishes[i].Tags), filepath.Ext(track.Place.Rel))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", track.Place, err)
		}
		sum, err := scan.SumAt(s.folders, track.Place)
		if err != nil {
			return nil, err
		}
		wishes[i].Path, wishes[i].Sum = path, sum
	}
	return wishes, nil
}

// keep stores the plan as a preview and names the album of the library
// that holds the release already.
func (s *Service) keep(planned model.Change, origin model.ChangeOrigin, wishes []plan.Wish, left []model.File) (Preview, error) {
	planned, err := s.changes.Preview(planned, origin)
	if err != nil {
		return Preview{}, err
	}
	existing, err := s.existing(wishes)
	return Preview{Change: planned, Others: left, Existing: existing}, err
}

// existing is the library folder that holds the release the wishes tag,
// or "".
func (s *Service) existing(wishes []plan.Wish) (string, error) {
	if len(wishes) == 0 {
		return "", nil
	}
	there, err := s.albums.OfRelease(wrkit.Get(wishes[0].Tags, model.TagReleaseID))
	if err != nil || len(there) == 0 {
		return "", err
	}
	return there[0], nil
}

// wanted is what a track should become: the proposal after the owner's
// rules and, if tidy, with the comment emptied. A bootleg takes only the
// mark: no rule changes it (E-03).
func (s *Service) wanted(now, proposal model.Tags, folder, releaseID string, tidy bool) model.Tags {
	if releaseID == "" && isBootleg(folder) {
		return proposal
	}
	want := s.rules.Tags.Wish(now, proposal)
	if tidy {
		want = s.rules.Tags.Tidy(want)
	}
	return want
}

// checkCount refuses a folder with more tracks than the release (a file
// without a place) and, for the automatic import, one with fewer: it takes
// whole albums only, and the folder may have lost a file since the search
// that called it sure (E-09).
func checkCount(files, tracks int, origin model.ChangeOrigin) error {
	if tracks < files {
		return fmt.Errorf("%w: folder %d, release %d", errCount, files, tracks)
	}
	if origin == model.OriginAuto && tracks != files {
		return fmt.Errorf("%w: %d of %d", errLacking, tracks-files, tracks)
	}
	return nil
}

// along is what comes along with the tracks of an inbox folder, and what
// stays. A file named like a cover that is no readable picture stays: it
// is no cover, so nothing is dropped or left out for it (E-18).
func (s *Service) along(wishes []plan.Wish, others []model.File, folder string, album *joined) (come []sideFile, sides []plan.Side, left []model.File, err error) {
	var usable, broken []model.File
	for _, file := range others {
		ok := true
		if coverRank(filepath.ToSlash(file.Name)) >= 0 {
			ok, err = scan.Readable(s.folders, model.Place{Root: model.RootInbox, Rel: filepath.Join(folder, file.Name)})
		}
		switch {
		case err != nil:
			return nil, nil, nil, err
		case ok:
			usable = append(usable, file)
		default:
			broken = append(broken, file)
		}
	}

	come, left = withSides(wishes, usable, folder)
	come, kept := album.sifted(come)
	left = append(left, kept...)
	sides, err = s.sidesOf(folder, come)
	return come, sides, append(left, broken...), err
}

// sidesOf reads the files of an inbox folder that come along.
func (s *Service) sidesOf(folder string, come []sideFile) ([]plan.Side, error) {
	sides := make([]plan.Side, 0, len(come))
	for _, side := range come {
		from := model.Place{Root: model.RootInbox, Rel: filepath.Join(folder, side.file.Name)}
		sum, err := scan.SumAt(s.folders, from)
		if err != nil {
			return nil, err
		}
		sides = append(sides, plan.Side{From: from, Sum: sum, Path: side.to})
	}
	return sides, nil
}

// Search finds the releases an inbox folder may be, by the album artist
// (else the artist), the album and the number of its tracks, and by the page
// it comes from (W-02), best match
// with the folder's tags first. Nothing changes.
func (s *Service) Search(ctx context.Context, folder string) ([]model.Candidate, error) {
	candidates, _, err := s.look(ctx, folder, askAnew)
	return candidates, err
}

// seen is what a search tells of the folder itself.
type seen struct {
	sound   model.Sound   // its sound (E-10)
	albums  []model.Group // the albums its files belong to (E-12)
	unheard bool          // see model.Found
}

// albumsOf tells which albums the files of an inbox folder belong to.
func (s *Service) albumsOf(folder string) ([]model.Group, error) {
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return nil, err
	}
	return s.partsOf(folder, found.Tracks)
}

// partsOf is albumsOf for the tracks already read.
func (s *Service) partsOf(folder string, tracks []model.Track) ([]model.Group, error) {
	names, err := scan.Names(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return nil, err
	}
	return match.Parts(folder, tracks, names), nil
}

// look is Search that also tells what the folder holds.
func (s *Service) look(ctx context.Context, folder string, fresh freshness) ([]model.Candidate, seen, error) {
	found, err := s.album(folder)
	if err != nil {
		return nil, seen{}, &folderError{err}
	}
	info := seen{sound: model.SoundOf(found.Tracks, 0)}
	if info.albums, err = s.partsOf(folder, found.Tracks); err != nil {
		return nil, seen{}, &folderError{err}
	}

	tags := found.Tracks[0].Tags
	artist := wrkit.Get(tags, model.TagAlbumArtist)
	if artist == "" {
		artist = wrkit.Get(tags, model.TagArtist)
	}
	query := model.Query{Artist: artist, Album: wrkit.Get(tags, model.TagAlbum), Tracks: len(found.Tracks)}
	// Tags without names are no search, but the sound may still be known.
	candidates, err := s.candidates(ctx, folder, query, fresh)
	nameless := errors.Is(err, errNoNames)
	if err != nil && !nameless {
		return nil, info, err
	}
	unnamed := err

	match.Order(found.Tracks)
	if err := s.score(ctx, found.Tracks, candidates, fresh); err != nil {
		return nil, info, err
	}
	heard, unheard, err := s.heardCandidates(ctx, folder, found.Tracks, query, candidates, fresh)
	if err != nil {
		return nil, info, err
	}
	info.unheard = unheard
	candidates = append(candidates, heard...)
	if nameless && len(candidates) == 0 {
		return nil, info, unnamed
	}

	rank(candidates, len(found.Tracks))
	return candidates, info, nil
}

// rank sorts the candidates for a folder of so many tracks: best match first,
// the unscored last. The score counts no missing or extra track, so among
// equals the closer number of tracks wins: for 12 files the album of 12 before
// the deluxe edition of 27. Then the one its source names.
func rank(candidates []model.Candidate, have int) {
	slices.SortStableFunc(candidates, func(a, b model.Candidate) int {
		unscored := func(c model.Candidate) int { return min(len(c.Unscored), 1) }
		off := func(c model.Candidate) int { return max(c.Tracks-have, have-c.Tracks) }
		return cmp.Or(cmp.Compare(unscored(a), unscored(b)), cmp.Compare(b.Match, a.Match), cmp.Compare(off(a), off(b)))
	})
}

// score scores each release against the folder's tags, each file as the
// track match assigns it, else in playing order. One that does not load (no
// audio tracks, merged away) stays, unscored.
func (s *Service) score(ctx context.Context, tracks []model.Track, candidates []model.Candidate, fresh freshness) error {
	for i, c := range candidates {
		release, err := s.release(ctx, c.ReleaseID, fresh)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !lasting(err) {
			return err // a score missing only for now would be kept
		}
		if err != nil {
			slog.Warn("score release", "id", c.ReleaseID, "err", err)
			candidates[i].Unscored = err.Error()
			continue
		}
		candidates[i] = completed(c, release)
		candidates[i].Match = wrkit.Similarity(assigned(tracks, release), release)
		candidates[i].Missing = max(len(release.Tracks)-len(tracks), 0)
	}
	return nil
}

// assigned is the folder's tags in the order of the release's tracks as
// match assigns them, or in playing order when it cannot. A track the
// folder lacks gets the album's tags without artist and title, which
// count for nothing in the score (E-09).
func assigned(tracks []model.Track, release model.Release) []model.Tags {
	order, err := match.Assign(tracks, release.Tracks)
	if err != nil {
		return tagsOf(tracks)
	}

	out := make([]model.Tags, len(order))
	for t, f := range order {
		if f != match.NoFile {
			out[t] = tracks[f].Tags
			continue
		}
		out[t] = maps.Clone(tracks[0].Tags)
		delete(out[t], model.TagTitle)
		delete(out[t], model.TagArtist)
	}
	return out
}

// pick puts the files in the order of the release's tracks, without the
// tracks the album lacks: out[i] is tracks[order[i]].
func pick(tracks []model.Track, order []int) []model.Track {
	out := make([]model.Track, 0, len(order))
	for _, f := range order {
		if f != match.NoFile {
			out = append(out, tracks[f])
		}
	}
	return out
}

// present keeps the release's tracks that have a file in order.
func present(release []model.ReleaseTrack, order []int) []model.ReleaseTrack {
	out := make([]model.ReleaseTrack, 0, len(order))
	for t, f := range order {
		if f != match.NoFile {
			out = append(out, release[t])
		}
	}
	return out
}

func tagsOf(tracks []model.Track) []model.Tags {
	out := make([]model.Tags, len(tracks))
	for i, track := range tracks {
		out[i] = track.Tags
	}
	return out
}

// proposal asks MusicBrainz, or lets the album propose its own tags; one
// from bootleg is marked as such (E-03), its other tags stay.
func (s *Service) proposal(ctx context.Context, folder string, found model.Folder, releaseID string, fresh freshness) (model.Release, error) {
	if releaseID != "" {
		return s.release(ctx, releaseID, fresh)
	}
	release := model.Release{Tracks: make([]model.ReleaseTrack, len(found.Tracks))}
	if !isBootleg(folder) {
		return release, nil
	}
	for i := range release.Tracks {
		release.Tracks[i].Tags = model.Tags{model.TagReleaseStatus: {statusBootleg}}
	}
	return release, nil
}

const (
	// bootlegLane is the inbox folder whose albums keep their own tags.
	bootlegLane = "bootleg"
	// statusBootleg is MusicBrainz' release status for a bootleg, the
	// mark such an album gets (owner, 21.12.2026).
	statusBootleg = "bootleg"
)

// isBootleg says whether an inbox folder lies in bootleg.
func isBootleg(folder string) bool { return strings.HasPrefix(folder, bootlegLane+"/") }

// lasting says whether a release fails to load for good: MusicBrainz does
// not know it (merged away) or it has no audio tracks. Any other failure
// (busy, refused, gone) may be over at the next try.
func lasting(err error) bool {
	return errors.Is(err, musicbrainz.ErrNotFound) || errors.Is(err, wrkit.ErrNoTracks)
}
