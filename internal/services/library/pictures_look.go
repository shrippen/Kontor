package library

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// How many pictures of each kind a search offers, and how many tracks it asks
// Deezer about.
const (
	mostFiles    = 20
	mostEmbedded = 4
	mostFronts   = 6
	mostMedia    = 12
	mostISRCs    = 3
)

// The services whose answers are kept (A-14).
const (
	askedArchive = "caa"
	askedDeezer  = "deezer"
)

const tagISRC = "ISRC"

// discComment finds the disc a comment of the archive names: "CD 2", "disc2".
var discComment = regexp.MustCompile(`(?i)\b(?:cd|disc|disk)\s*(\d{1,2})\b`)

// look collects the offers of one search.
type look struct {
	s      *Service
	owner  string
	found  []model.Offer
	seen   map[string]bool // sum and whether of a disc
	missed map[model.PictureSource]bool
	// room is what is left of repos.MaxStored, leftOut what had none.
	room, leftOut int
}

func (s *Service) newLook(owner string) *look {
	return &look{s: s, owner: owner, seen: map[string]bool{}, missed: map[model.PictureSource]bool{}, room: repos.MaxStored}
}

// add offers a picture from elsewhere, once, which is kept whole; ok says
// whether it is one, added is the offer if it is new and had room.
func (l *look) add(data []byte, source model.PictureSource, note string, medium bool) (added *model.Offer, ok bool) {
	offer, ok := offerOf(data, source, note)
	if !ok {
		return nil, false
	}
	if !l.first(offer.Sum, medium) {
		return nil, true
	}
	if len(data) > l.room {
		l.leftOut++
		return nil, true
	}
	l.room -= len(data)
	offer.Medium, offer.Picture = medium, data
	l.found = append(l.found, offer)
	return &l.found[len(l.found)-1], true
}

// addFile offers a picture that lies on the disk, once: only its small copy
// and its place are kept. false if it is none or offered already.
func (l *look) addFile(data []byte, source model.PictureSource, note string, place model.Place) bool {
	offer, ok := offerOf(data, source, note)
	if !ok || !l.first(offer.Sum, false) {
		return false
	}
	offer.Place = place
	l.found = append(l.found, offer)
	return true
}

func (l *look) first(sum string, medium bool) bool {
	key := sum + strconv.FormatBool(medium)
	seen := l.seen[key]
	l.seen[key] = true
	return !seen
}

// save stores what was found.
func (l *look) save() error {
	return l.s.pictures.Offers.Found(l.owner, l.found, sources(l.missed), l.leftOut, time.Now())
}

// lookAlbum gathers the covers of an album: what lies in it, then what the
// archive has, and Deezer if the archive has no front (C-03) or the owner asks
// for it. An archive that does not answer has not said it has none.
func (s *Service) lookAlbum(ctx context.Context, entry model.Entry, deezer DeezerUse) error {
	l := s.newLook(AlbumOwner(entry.Album.Folder))
	if err := l.folder(ctx, entry.Album.Folder); err != nil {
		return err
	}
	l.embedded(ctx, entry)
	front, err := l.archive(ctx, entry)
	if err != nil {
		return err
	}
	if deezer == DeezerAsked || !front && !l.missed[model.SourceArchive] {
		found, err := l.deezer(ctx, entry)
		if err != nil {
			return err
		}
		switch {
		case deezer != DeezerAsked || found || l.missed[model.SourceDeezer]:
		case slices.ContainsFunc(entry.Tracks, hasISRC):
			l.missed[model.DeezerEmpty] = true
		default:
			l.missed[model.DeezerBlind] = true
		}
	}
	return l.save()
}

// folder offers the picture files below the album's folder.
func (l *look) folder(ctx context.Context, folder string) error {
	place := model.Place{Root: model.RootLibrary, Rel: folder}
	names, err := scan.Names(l.s.folders, place)
	if err != nil {
		return err
	}
	slices.Sort(names)

	count := 0
	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if count == mostFiles {
			break
		}
		if !model.PictureExts[extOf(name)] {
			continue
		}
		at := model.Place{Root: place.Root, Rel: path.Join(folder, filepath.ToSlash(name))}
		data, err := scan.ReadPicture(l.s.folders, at)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if l.addFile(data, model.SourceFolder, name, at) {
			count++
		}
	}
	return nil
}

// embedded offers the front pictures inside the tracks. A track that cannot be
// read offers none.
func (l *look) embedded(ctx context.Context, entry model.Entry) {
	count := 0
	for _, track := range entry.Tracks {
		if track.Pictures == 0 || count == mostEmbedded || ctx.Err() != nil {
			continue
		}
		// The catalogue keeps no place of a track, only its name.
		place := model.Place{Root: model.RootLibrary, Rel: path.Join(entry.Album.Folder, track.Name)}
		pictures, err := scan.Pictures(l.s.folders, place)
		if err != nil {
			slog.Warn("pictures of a track", "track", place.Rel, "err", err)
			continue
		}
		if l.addFile(scan.Front(pictures), model.SourceEmbedded, track.Name, place) {
			count++
		}
	}
}

// archive offers the covers of the release, else of its group, and the
// pictures of its discs. front says whether it had a cover.
func (l *look) archive(ctx context.Context, entry model.Entry) (front bool, err error) {
	release, group := entry.Album.ReleaseID, firstTag(entry, model.TagReleaseGroupID)
	images, err := l.listed(ctx, coverart.Release, release)
	if err != nil {
		return false, err
	}
	front, err = l.images(ctx, images)
	if err != nil || front {
		return front, err
	}

	images, err = l.listed(ctx, coverart.ReleaseGroup, group)
	if err != nil {
		return false, err
	}
	return l.images(ctx, slices.DeleteFunc(images, func(one coverart.Image) bool { return !one.Front }))
}

// images loads the fronts and disc pictures of a listing.
func (l *look) images(ctx context.Context, images []coverart.Image) (front bool, err error) {
	fronts, media := 0, 0
	for _, image := range images {
		if image.Front && fronts < mostFronts && l.load(ctx, image, false) {
			fronts++
		}
		if image.Medium && media < mostMedia && l.load(ctx, image, true) {
			media++
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
	}
	return fronts > 0, nil
}

// load offers one picture of the archive; one loaded before is not loaded
// again.
func (l *look) load(ctx context.Context, image coverart.Image, medium bool) bool {
	data, err := l.s.pictures.Offers.Loaded(l.owner, image.Address)
	if err != nil {
		slog.Warn("pictures loaded before", "err", err)
	}
	if data == nil {
		data, err = l.s.pictures.Sources.Load(ctx, image.Address)
	}
	if err != nil {
		slog.Warn("cover art archive", "err", err)
		l.missed[model.SourceArchive] = true
		return false
	}
	added, ok := l.add(data, model.SourceArchive, image.Comment, medium)
	if added != nil {
		added.Address, added.Disc = image.Address, discOf(image.Comment)
	}
	return ok
}

// listed is the archive's list for an ID, from the answers kept if it is young
// enough. A failure is a miss, not an error.
func (l *look) listed(ctx context.Context, kind, id string) ([]coverart.Image, error) {
	// The ID is of a tag and goes into an address.
	if !musicbrainz.ValidID(id) {
		return nil, nil
	}
	var out []coverart.Image
	err := l.s.asked(askedArchive, kind+"/"+id, &out, func() (bool, error) {
		var err error
		out, err = l.s.pictures.Sources.List(ctx, kind, id)
		return len(out) > 0, err
	})
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	slog.Warn("cover art archive", "err", err)
	l.missed[model.SourceArchive] = true
	return nil, nil
}

func hasISRC(track model.TrackRow) bool { return len(track.Tags[tagISRC]) > 0 }

// deezer offers the cover Deezer has of the album of one of the tracks (C-03);
// found says whether it has one.
func (l *look) deezer(ctx context.Context, entry model.Entry) (found bool, err error) {
	tried := 0
	for _, track := range entry.Tracks {
		values := track.Tags[tagISRC]
		if len(values) == 0 || tried == mostISRCs {
			continue
		}
		tried++
		album, err := l.albumOf(ctx, values[0])
		if errors.Is(err, coverart.ErrISRC) {
			continue
		}
		if err == nil && album.Cover == "" {
			continue
		}
		var data []byte
		if err == nil {
			data, err = l.s.pictures.Sources.LoadDeezer(ctx, album.Cover)
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil {
			slog.Warn("deezer", "err", err)
			l.missed[model.SourceDeezer] = true
			return false, nil
		}
		_, found = l.add(data, model.SourceDeezer, album.Title, false)
		return found, nil
	}
	return false, nil
}

func (l *look) albumOf(ctx context.Context, isrc string) (album coverart.Album, err error) {
	err = l.s.asked(askedDeezer, isrc, &album, func() (bool, error) {
		var err error
		album, err = l.s.pictures.Sources.Deezer(ctx, isrc)
		return album.Cover != "", err
	})
	return album, err
}

// asked fills into with the answer kept for a request, else with that of ask,
// which says whether the service had something. Errors are not kept (A-14).
func (s *Service) asked(service, request string, into any, ask func() (bool, error)) error {
	store, now := s.pictures.Answers, time.Now()
	since := repos.Since{Found: now.Add(-s.pictures.AnswersFor), Missed: now.Add(-s.pictures.MissesFor)}
	answer, ok, err := store.Get(service, request, since)
	if err != nil {
		return err
	}
	if ok && answer == "" {
		return nil
	}
	if ok {
		return json.Unmarshal([]byte(answer), into)
	}

	found, err := ask()
	if err != nil {
		return err
	}
	text := []byte{}
	if found {
		if text, err = json.Marshal(into); err != nil {
			return err
		}
	}
	return store.Set(service, request, string(text), now)
}

// discOf is the disc a comment names, 0 for none.
func discOf(comment string) int {
	found := discComment.FindStringSubmatch(comment)
	if found == nil {
		return 0
	}
	disc, _ := strconv.Atoi(found[1])
	return disc
}

// firstTag is the first value of a tag among the tracks, or "".
func firstTag(entry model.Entry, name string) string {
	for _, track := range entry.Tracks {
		if values := track.Tags[name]; len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
