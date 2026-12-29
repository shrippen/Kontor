package library

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
)

// The picture of an artist (C-02):
//
//	Ann/artist.jpg                 where all below Ann is by Ann
//	<artist_images>/<MBID>.jpg     else, if artist_images is set
//
// Navidrome also reads artist.* in an album folder and up to three above
// (A-15): those count as there.

// artistUp is how many folders above an album Navidrome looks in.
const artistUp = 3

// imageFolderKey starts the folder of a change in the folder of artist
// pictures: a plain name would be taken for a folder of the library.
const imageFolderKey = "artists:"

var (
	// ErrNoArtist means the catalogue has no album of this artist.
	ErrNoArtist = model.NotFound("no album of this artist")
	// ErrNoPlace means there is nowhere to put a picture of the artist.
	ErrNoPlace = model.Unavailable("this artist has no folder of its own, and artist_images is not set")
)

// Artist is an artist of the library and where its picture goes.
type Artist struct {
	ID, Name string
	Folder   string // its own folder below the library, or ""
	Images   bool   // artist_images is set
}

// Owner names the pictures of the artist.
func (a Artist) Owner() string { return artistOwner + a.ID }

// Key is the folder of the changes of the picture, "" if there is no place.
func (a Artist) Key() string {
	switch {
	case a.Folder != "":
		return a.Folder
	case a.Images:
		return imageFolderKey + a.ID
	}
	return ""
}

// Pictured tells whom the key of a job of pictures names: an artist, by
// Owner or Key, else the album of this folder, by AlbumOwner or itself.
// ErrNoArtist once the artist has no album left.
func (s *Service) Pictured(key string) (artist Artist, folder string, err error) {
	if folder, ok := strings.CutPrefix(key, albumOwner); ok {
		return Artist{}, folder, nil
	}
	for _, prefix := range []string{artistOwner, imageFolderKey} {
		if id, ok := strings.CutPrefix(key, prefix); ok {
			artist, _, err = s.artist(id)
			return artist, "", err
		}
	}

	// A folder is the artist's own, which lies above albums, or an album's.
	credits, err := s.albums.Credits()
	if err != nil {
		return Artist{}, "", err
	}
	for _, c := range credits {
		if c.ArtistID == "" || !strings.HasPrefix(c.Folder, key+"/") {
			continue
		}
		artist, _, err = s.artist(c.ArtistID)
		if err == nil && artist.Folder == key {
			return artist, "", nil
		}
	}
	return Artist{}, key, nil
}

// Portrait is what the page of an artist's picture shows.
type Portrait struct {
	Artist
	Choice
}

// Portrait returns the page of an artist's picture.
func (s *Service) Portrait(id string) (Portrait, error) {
	artist, _, err := s.artist(id)
	if err != nil {
		return Portrait{}, err
	}
	choice, err := s.choice(artist.Owner(), artist.Key())
	return Portrait{Artist: artist, Choice: choice}, err
}

// Portrayable says whether the artist has albums, so a picture to choose.
func (s *Service) Portrayable(id string) (bool, error) {
	_, _, err := s.artist(id)
	if errors.Is(err, ErrNoArtist) {
		return false, nil
	}
	return err == nil, err
}

// artist reads an artist and its album folders from the catalogue.
func (s *Service) artist(id string) (Artist, []string, error) {
	// The ID goes into a file name.
	if !musicbrainz.ValidID(id) {
		return Artist{}, nil, ErrNoArtist
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return Artist{}, nil, err
	}
	out := Artist{ID: id, Images: s.folders[model.RootArtists] != ""}
	var folders []string
	for _, c := range credits {
		if c.ArtistID != id {
			continue
		}
		folders, out.Name = append(folders, c.Folder), c.Artist
	}
	if folders == nil {
		return Artist{}, nil, ErrNoArtist
	}
	out.Folder = s.ownFolder(out, folders, credits)
	return out, folders, nil
}

// ownFolder is the folder above the artist's albums that bears its name and
// holds nothing of others, or "".
func (s *Service) ownFolder(artist Artist, folders []string, credits []model.Credit) string {
	named := func(folder string) bool {
		base := path.Base(folder)
		return model.SameAnyCase(base, artist.Name) || model.SameAnyCase(base, s.rules.Folder(artist.Name))
	}
	alone := func(folder string) bool {
		return !slices.ContainsFunc(credits, func(c model.Credit) bool {
			other := c.ArtistID != artist.ID && (c.ArtistID != "" || !model.SameAnyCase(c.Artist, artist.Name))
			return other && strings.HasPrefix(c.Folder, folder+"/")
		})
	}
	for _, album := range slices.Sorted(slices.Values(folders)) {
		for folder := path.Dir(album); folder != "."; folder = path.Dir(folder) {
			if named(folder) && alone(folder) {
				return folder
			}
		}
	}
	return ""
}

// AskPortraitLook queues a look for the pictures of an artist that are there.
func (s *Service) AskPortraitLook(id string) error {
	if s.pictures.Offers == nil {
		return ErrNoOffer
	}
	artist, folders, err := s.artist(id)
	if err != nil {
		return err
	}
	return s.queueLook(artist.Owner(), func(ctx context.Context) error { return s.lookArtist(ctx, artist, folders) })
}

// lookArtist offers every picture of the artist Navidrome would read.
func (s *Service) lookArtist(ctx context.Context, artist Artist, folders []string) error {
	l := s.newLook(artist.Owner())
	for _, place := range placesOf(artist, folders) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		names, err := scan.Files(s.folders, place)
		if err != nil {
			return err
		}
		for _, name := range names {
			if !shows(artist, place, name) {
				continue
			}
			at := model.Place{Root: place.Root, Rel: path.Join(place.Rel, name)}
			data, err := scan.ReadPicture(s.folders, at)
			if err != nil {
				return err
			}
			l.addFile(data, model.SourceThere, at.String(), at)
		}
	}
	return l.save()
}

// placesOf are the folders a picture of the artist may lie in.
func placesOf(artist Artist, folders []string) []model.Place {
	var out []model.Place
	add := func(place model.Place) {
		if !slices.Contains(out, place) {
			out = append(out, place)
		}
	}
	if artist.Folder != "" {
		add(model.Place{Root: model.RootLibrary, Rel: artist.Folder})
	}
	for _, folder := range folders {
		for up := 0; up <= artistUp; up++ {
			add(model.Place{Root: model.RootLibrary, Rel: folder})
			if folder == "." {
				break
			}
			folder = path.Dir(folder)
		}
	}
	if artist.Images {
		add(model.Place{Root: model.RootArtists, Rel: "."})
	}
	return out
}

// shows says whether a file of a place is a picture of this artist: in the
// image folder by its ID or name, elsewhere "artist.*".
func shows(artist Artist, place model.Place, name string) bool {
	if place.Root != model.RootArtists {
		return model.IsArtistPicture(name)
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return model.PictureExts[strings.ToLower(ext)] && (strings.EqualFold(stem, artist.ID) || model.SameAnyCase(stem, artist.Name))
}

// AskPortrait queues the preview of the picture picked for an artist.
func (s *Service) AskPortrait(id, sum string) error {
	if s.edits.queue == nil || !s.edits.queue.Serving() || s.pictures.Offers == nil {
		return ErrReadOnly
	}
	artist, _, err := s.artist(id)
	if err != nil {
		return err
	}
	if artist.Key() == "" {
		return ErrNoPlace
	}
	offer, err := s.pictures.Offers.Get(artist.Owner(), sum)
	if err != nil {
		return err
	}
	return s.edits.queue.Add(jobs.Job{Kind: runPictures, Key: artist.Key(), Run: func(context.Context) error {
		return s.previewPortrait(artist, offer)
	}})
}

// previewPortrait puts the picture in its one place, and the pictures that
// stand there for the artist in the trash.
func (s *Service) previewPortrait(artist Artist, offer model.Offer) error {
	place, stem := model.Place{Root: model.RootArtists, Rel: "."}, artist.ID
	if artist.Folder != "" {
		place, stem = model.Place{Root: model.RootLibrary, Rel: artist.Folder}, model.ArtistStem
	}
	names, err := scan.Files(s.folders, place)
	if err != nil {
		return err
	}

	data, err := s.pictureOf(offer)
	if err != nil {
		return err
	}

	pictures := plan.Pictures{Title: artist.Name, Folder: artist.Key()}
	for _, name := range names {
		if !shows(artist, place, name) {
			continue
		}
		if err := s.setAside(&pictures, model.Place{Root: place.Root, Rel: path.Join(place.Rel, name)}); err != nil {
			return err
		}
	}
	to := model.Place{Root: place.Root, Rel: path.Join(place.Rel, stem+scan.PictureExt(data))}
	pictures.New = []plan.Picture{{Place: to, Content: string(data)}}
	planned, err := plan.Swap(pictures, time.Now())
	if err != nil {
		return err
	}
	_, err = s.edits.changes.Preview(planned, model.OriginOwner)
	return err
}
