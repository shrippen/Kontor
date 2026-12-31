// Package prepare works out what taking a folder of the inbox into the
// library would do.
package prepare

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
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
	"kontor/internal/settings"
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

// Planner works out what the import of an inbox folder would do: the tags,
// paths and files. It changes nothing and knows nothing of the queue, the
// stored searches or the page; who asks hands in what it needs of those.
type Planner struct {
	folders  files.Folders
	mb       *musicbrainz.Client
	lyrics   Lyrics      // nil: no lyrics are asked for
	meter    Meter       // nil: no loudness tags
	tempo    Tempo       // nil: no BPM
	keys     Keys        // nil: no key
	spectrum Spectrum    // nil: replacements are not measured
	judge    Judge       // of replacements
	genres   Genres      // nil: no genres are asked for
	archive  Archive     // nil: no cover is asked for
	unusable error       // what archive answers for a picture that cannot be used
	rest     archiveRest // of the archive after a failure
	now      func() time.Time
	prints   *prints         // nil: no fingerprints are taken
	memory   memory          // what mb, lyrics, genres, the archive and fingerprints answered (Remember)
	changes  *change.Service // only to keep the preview
	albums   *repos.Albums   // the catalogue: what the library holds already (E-10)
	rules    Rules
}

// New returns a planner; without lyrics no texts are asked for.
func New(folders files.Folders, mb *musicbrainz.Client, lyrics Lyrics, changes *change.Service, albums *repos.Albums, rules Rules) *Planner {
	return &Planner{folders: folders, mb: mb, lyrics: lyrics, changes: changes, albums: albums, rules: rules}
}

// FolderFault says whether a search failed on the folder itself.
func FolderFault(err error) bool { return errors.As(err, new(*folderError)) }

// Transient says whether a failure may be over at a later try: it says
// nothing about the folder, and the release is not gone for good.
func Transient(err error) bool { return errors.As(err, new(*outsideError)) && !lasting(err) }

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
	// Names says which name artists get, by country; zero: the original.
	Names settings.ArtistLanguage
	// Prefer picks among editions that match equally well.
	Prefer settings.PreferRelease
	// Books are the inbox folders of the libraries of audiobooks, such as
	// "auto/Audiobooks": what lies there is no music.
	Books []string
}

// Preview is what an import would do.
type Preview struct {
	Change model.Change
	Others []model.File // files in the folder that would not come along
	// Existing is the library folder that holds the release already (E-10), or "".
	Existing string
}

// Preview plans the import of an inbox folder as a MusicBrainz release;
// without a release the album keeps the tags it has. origin says who asked,
// mode what to do with the album of the library that is there already; old
// is its folder: with PreviewReplace it goes to the trash, with PreviewJoin
// it takes the tracks it lacks.
func (p *Planner) Preview(ctx context.Context, folder, releaseID string, origin model.ChangeOrigin, mode PreviewMode, old string) (Preview, error) {
	return p.PreviewPaired(ctx, folder, releaseID, origin, mode, old, nil, nil)
}

// PreviewPaired is Preview with the files assigned as the owner chose (pair);
// nil leaves that to match. searched are the releases of the folder's search,
// best first, which the report of the import names.
func (p *Planner) PreviewPaired(ctx context.Context, folder, releaseID string, origin model.ChangeOrigin, mode PreviewMode, old string, pair *model.Pairing, searched []model.Candidate) (Preview, error) {
	found, err := p.album(folder)
	if err != nil {
		return Preview{}, err
	}
	match.Order(found.Tracks)

	fresh := freshFor(origin, releaseID)
	release, err := p.proposal(ctx, folder, found, releaseID, fresh)
	if err != nil {
		return Preview{}, &outsideError{err}
	}
	release = p.namesAsThere(mode, old, release)

	whole := release.Tracks

	got, err := p.arrange(ctx, folder, found.Tracks, release.Tracks, arranging{releaseID, origin, pair})
	if err != nil {
		return Preview{}, err
	}
	found.Tracks, release.Tracks = got.tracks, got.release
	// Before wishesOf: a bootleg's wish is the proposal itself and grows.
	proposed := proposedBy(found.Tracks, release.Tracks)

	tidy := p.rules.Tidy && !(releaseID == "" && IsBootleg(folder))
	kept, err := p.protectedIn(mode, releaseID, old)
	if err != nil {
		return Preview{}, err
	}
	by := terms{folder, releaseID, old, tidy, fresh, kept}
	wishes, noGenres, err := p.wishesOf(ctx, found.Tracks, release.Tracks, by)
	album, wishes, err := p.joining(mode, old, releaseID, whole, wishes, err)
	if err != nil {
		return Preview{}, err
	}
	noGenres = p.missed(noGenres, wishes)
	if err := p.listen(ctx, wishes, album.gains()); err != nil {
		return Preview{}, err
	}

	come, sides, left, err := p.along(wishes, found.Others, folder, album)
	if err != nil {
		return Preview{}, err
	}

	made, err := p.newFiles(ctx, wishes, come, by, album)
	if err != nil {
		return Preview{}, err
	}

	planned, err := plan.Import(titled(folder, wishes), wishes, sides, made.written, made.images)
	if err != nil {
		return Preview{}, err
	}
	if planned, err = p.placed(ctx, planned, mode, old, album); err != nil {
		return Preview{}, err
	}
	if mode == PreviewReplace {
		planned.Doubts, err = p.doubtsOf(ctx, folder, old, wishes)
	}
	if err != nil {
		return Preview{}, err
	}
	planned = plan.Clear(planned, filepath.ToSlash(folder), time.Now())
	planned.Proposed, planned.Spared = kept.applies, kept.tags
	planned.Report = p.reportOf(decided{searched: searched, release: releaseIDOf(releaseID), origin: origin, proposed: proposed,
		wishes: wishes, terms: by, sides: sides, made: made, album: album, noGenres: noGenres})
	left = append(left, got.excluded...)
	return p.keep(planned, origin, wishes, append(left, album.staying(folder)...))
}

// titled is what the history calls an import: album and artist as its tags will
// say ("Fog – Ann"), as for an edit; without an album the folder's name.
func titled(folder string, wishes []plan.Wish) string {
	if len(wishes) == 0 {
		return filepath.Base(folder)
	}
	tags := plan.Merge(wishes[0].Track.Tags, wishes[0].Tags)
	album := model.Album{Title: strings.Join(wrkit.Values(tags, model.TagAlbum), "; "), Artist: strings.Join(wrkit.Values(tags, model.TagAlbumArtist), "; ")}
	if album.Title == "" {
		return filepath.Base(folder)
	}
	return album.HistoryName()
}

// album reads an inbox folder that holds music.
func (p *Planner) album(folder string) (model.Folder, error) {
	if p.rules.touchBooks(folder) {
		return model.Folder{}, fmt.Errorf("%w: %s", errBooks, folder)
	}
	found, err := scan.Folder(p.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err == nil && len(found.Tracks) == 0 {
		err = fmt.Errorf("%w: %s", errEmpty, folder)
	}
	return found, err
}

// newFiles are those an import writes itself, and what it does with the
// embedded pictures of its copies.
type newFiles struct {
	written []plan.Written
	images  model.ImageAction
	lyrics  map[string]model.LyricSource // by path, of the texts fetched
	cover   model.ArchiveAnswer          // of the archive, "" if not asked
}

// newFiles is the cover taken out of the tracks or else fetched, and lyrics.
// album is the one the import joins, else nil: none takes the place of a
// file there.
func (p *Planner) newFiles(ctx context.Context, wishes []plan.Wish, come []sideFile, by terms, album *joined) (newFiles, error) {
	var out newFiles
	cover, images, err := p.coverOf(wishes, come, by.tidy, album)
	if err != nil {
		return out, err
	}
	if len(cover) == 0 {
		if cover, out.cover, err = p.archived(ctx, wishes, come, by, album); err != nil {
			return out, err
		}
	}
	lyrics, from, err := p.lyricsFor(ctx, wishes, come)
	// The only picture stays in the tracks when a broken file has its name.
	if len(cover) > 0 && !album.takes(cover[0].Path) {
		images = model.ImagesKeep
	}
	out.images, out.lyrics = images, from
	out.written = slices.DeleteFunc(append(cover, lyrics...), func(file plan.Written) bool { return !album.takes(file.Path) })
	return out, err
}

// terms say how an import turns proposals into wishes.
type terms struct {
	folder, releaseID string
	old               string // the album replaced or joined, or ""
	tidy              bool
	fresh             Freshness
	kept              protected
}

// wishesOf is what each track should become, with its path in the library
// and the hash of its file; release holds the tags proposed for each. The
// genres come first: a path rule may name them. noGenres is why asking for
// them failed, or "".
func (p *Planner) wishesOf(ctx context.Context, tracks []model.Track, release []model.ReleaseTrack, by terms) (wishes []plan.Wish, noGenres string, err error) {
	wishes = make([]plan.Wish, 0, len(tracks))
	for i, track := range tracks {
		wishes = append(wishes, plan.Wish{Track: track, Tags: p.wanted(track, release[i].Tags, by)})
	}
	err = p.classify(ctx, wishes, by.fresh)
	if failed, ok := errors.AsType[*genresError](err); ok {
		noGenres, err = failed.Error(), nil
	}
	if err != nil {
		return nil, "", err
	}

	var among *paths.Catalogue
	for i := range wishes {
		track := wishes[i].Track
		tags, ext := plan.Merge(track.Tags, wishes[i].Tags), track.Ending()
		if among == nil {
			var err error
			if among, err = p.namesakes(tags, ext, by.old); err != nil {
				return nil, "", fmt.Errorf("%s: %w", track.Place, err)
			}
		}
		path, err := p.rules.Paths.TrackAmong(tags, ext, among, "")
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", track.Place, err)
		}
		sum, err := scan.SumAt(p.folders, track.Place)
		if err != nil {
			return nil, "", err
		}
		wishes[i].Path, wishes[i].Sum = path, sum
	}
	return wishes, noGenres, nil
}

// keep stores the plan as a preview and names the album of the library
// that holds the release already.
func (p *Planner) keep(planned model.Change, origin model.ChangeOrigin, wishes []plan.Wish, left []model.File) (Preview, error) {
	planned, err := p.changes.Preview(planned, origin)
	if err != nil {
		return Preview{}, err
	}
	existing, err := p.existing(wishes)
	return Preview{Change: planned, Others: left, Existing: existing}, err
}

// existing is the library folder that holds the release the wishes tag,
// or "".
func (p *Planner) existing(wishes []plan.Wish) (string, error) {
	if len(wishes) == 0 {
		return "", nil
	}
	there, err := p.albums.OfRelease(wrkit.Get(wishes[0].Tags, model.TagReleaseID))
	if err != nil || len(there) == 0 {
		return "", err
	}
	return there[0], nil
}

// wanted is what a track should become: the proposal after the owner's
// rules and, if tidy, with the comment emptied; protected fields come from
// the album. A bootleg takes only the mark: no rule changes it (E-03).
func (p *Planner) wanted(track model.Track, proposal model.Tags, by terms) model.Tags {
	if by.releaseID == "" && IsBootleg(by.folder) {
		by.kept.apply(track.Tags, proposal)
		return proposal
	}
	want := p.rules.Tags.Wish(track.Tags, p.rules.Tags.OfferGenres(proposal, track.Named()))
	if by.tidy {
		want = p.rules.Tags.Tidy(want)
	}
	by.kept.apply(track.Tags, want)
	if !plan.KeepsGenre(by.kept.tags) {
		p.rules.Tags.OwnGenres(track.Tags, want, track.Named())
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
func (p *Planner) along(wishes []plan.Wish, others []model.File, folder string, album *joined) (come []sideFile, sides []plan.Side, left []model.File, err error) {
	var usable, broken []model.File
	for _, file := range others {
		ok := true
		if model.CoverRank(filepath.ToSlash(file.Name)) >= 0 {
			ok, err = scan.Readable(p.folders, model.Place{Root: model.RootInbox, Rel: filepath.Join(folder, file.Name)})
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
	sides, err = p.sidesOf(folder, come)
	return come, sides, append(left, broken...), err
}

// sidesOf reads the files of an inbox folder that come along.
func (p *Planner) sidesOf(folder string, come []sideFile) ([]plan.Side, error) {
	sides := make([]plan.Side, 0, len(come))
	for _, side := range come {
		from := model.Place{Root: model.RootInbox, Rel: filepath.Join(folder, side.file.Name)}
		sum, err := scan.SumAt(p.folders, from)
		if err != nil {
			return nil, err
		}
		sides = append(sides, plan.Side{From: from, Sum: sum, Path: side.to})
	}
	return sides, nil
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

// proposal asks MusicBrainz, or lets the album propose its own tags; one
// from bootleg is marked as such (E-03), its other tags stay.
func (p *Planner) proposal(ctx context.Context, folder string, found model.Folder, releaseID string, fresh Freshness) (model.Release, error) {
	if releaseID != "" {
		return p.release(ctx, releaseID, fresh)
	}
	release := model.Release{Tracks: make([]model.ReleaseTrack, len(found.Tracks))}
	if !IsBootleg(folder) {
		return release, nil
	}
	for i := range release.Tracks {
		release.Tracks[i].Tags = model.Tags{model.TagReleaseStatus: {statusBootleg}}
	}
	return release, nil
}

const (
	// BootlegLane is the inbox folder whose albums keep their own tags.
	BootlegLane = "bootleg"
	// statusBootleg is MusicBrainz' release status for a bootleg, the
	// mark such an album gets (owner, 21.12.2026).
	statusBootleg = "bootleg"
)

// IsBootleg says whether an inbox folder lies in bootleg.
func IsBootleg(folder string) bool { return strings.HasPrefix(folder, BootlegLane+"/") }
