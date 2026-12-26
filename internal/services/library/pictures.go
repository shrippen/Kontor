package library

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"time"

	"kontor/internal/drivers/coverart"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// Choosing pictures (C-01 to C-04). Nothing is written before the owner has
// seen the preview.
//
//	AskLook ─► jobs: folder, tracks, archive, Deezer ─► picture_offers
//	Upload ──────────────────────────────────────────►
//	AskPreview ─► jobs: plan, preview ─► AskPictureWrite ─► jobs: apply

const (
	// runLook searches the disk and the services; runPictures is the preview
	// and the writing.
	runLook     jobs.Kind = "library.look"
	runPictures jobs.Kind = "library.pictures"

	// offersFor is how long what was found is kept to choose from.
	offersFor = 7 * 24 * time.Hour
)

var (
	// ErrPicture means an upload is no picture that can be used.
	ErrPicture = model.BadInput("this is no JPEG, PNG or WebP picture of at most 20 MB and 64 megapixels")
	// ErrNoChoice means nothing was picked.
	ErrNoChoice = model.BadInput("choose a picture first")
	// ErrNoOffer means the picture picked is not there any more.
	ErrNoOffer = repos.ErrNoOffer
	// ErrFull means an upload has no room beside what is kept already.
	ErrFull = model.BadInput("the pictures kept to choose from are too large together")
)

// PictureSources are the services asked for pictures.
type PictureSources interface {
	List(ctx context.Context, kind, id string) ([]coverart.Image, error)
	Load(ctx context.Context, address string) ([]byte, error)
	Deezer(ctx context.Context, isrc string) (coverart.Album, error)
	LoadDeezer(ctx context.Context, address string) ([]byte, error)
}

// Pictures is what choosing pictures needs.
type Pictures struct {
	Offers  *repos.Offers
	Answers *repos.Answers
	Sources PictureSources
	// Looks runs the searches, also while read-only: they change no file.
	Looks *jobs.Queue
	// AnswersFor and MissesFor say how long an answer of a service is kept.
	AnswersFor, MissesFor time.Duration
	// Tidy takes the pictures out of the tracks of an album that gets a cover
	// file (E-18).
	Tidy bool
}

// UsePictures lets the owner choose pictures. Call it after UseChanges and
// before the pages are served.
func (s *Service) UsePictures(p Pictures) { s.pictures = p }

// Choice is what a page shows of the pictures of an album or an artist.
type Choice struct {
	Can     bool // false while read-only: nothing is written
	Looking bool // a search waits or runs
	Looked  bool
	Missed  []model.PictureSource // services that failed in the last search
	LeftOut int                   // pictures the last search had no room for
	Writing bool                  // a preview or the writing waits or runs
	Failed  error                 // of the search, else of the preview or the writing
	Offers  []model.Offer
	Planned *Plan // the preview, or nil
}

// Plan is a preview of new pictures.
type Plan struct {
	ID     int64
	New    []Placed // pictures written, by their sum
	Gone   []string // pictures that go to the trash
	Tracks int      // tracks that lose the pictures inside
}

// Placed is a picture at its place.
type Placed struct{ Place, Sum string }

// choice reads what there is to choose for an owner, whose changes are those
// of folder.
func (s *Service) choice(owner, folder string) (Choice, error) {
	out := Choice{}
	if s.pictures.Offers == nil {
		return out, nil
	}
	looks, writes := s.pictures.Looks, s.edits.queue
	out.Can = writes != nil && writes.Serving()
	out.Looking = looks.Busy(runLook, owner)
	out.Writing = writes != nil && writes.Busy(runPictures, folder)

	look, err := s.pictures.Offers.Look(owner)
	if err != nil {
		return out, err
	}
	out.Looked, out.Missed, out.LeftOut = !look.At.IsZero(), look.Missed, look.LeftOut
	if out.Offers, err = s.pictures.Offers.List(owner); err != nil {
		return out, err
	}
	out.Failed = looks.Err(runLook, owner)
	if writes == nil || out.Writing {
		return out, nil
	}
	if out.Failed == nil {
		out.Failed = writes.Err(runPictures, folder)
	}
	out.Planned, err = s.planned(folder)
	return out, err
}

// planned tells the preview of new pictures for a folder, or nil.
func (s *Service) planned(folder string) (*Plan, error) {
	change, err := s.edits.changes.PlannedPictures(folder)
	if err != nil || change.ID == 0 {
		return nil, err
	}

	out := &Plan{ID: change.ID}
	for _, step := range change.Steps {
		switch {
		case step.Kind == model.StepWrite:
			out.New = append(out.New, Placed{Place: step.To.String(), Sum: step.FromSum})
		case step.Kind == model.StepCopy:
			out.Tracks++
		case model.PictureExts[extOf(step.From.Rel)]:
			out.Gone = append(out.Gone, step.From.String())
		}
	}
	return out, nil
}

// PictureData returns an offer of an owner with its picture, to be shown.
func (s *Service) PictureData(owner, sum string) (model.Offer, error) {
	if s.pictures.Offers == nil {
		return model.Offer{}, ErrNoOffer
	}
	return s.pictures.Offers.Get(owner, sum)
}

// Upload keeps a picture of the owner to choose from.
func (s *Service) Upload(owner string, data []byte) error {
	if s.pictures.Offers == nil {
		return ErrNoOffer
	}
	offer, ok := offerOf(data, model.SourceUpload, "")
	if !ok {
		return ErrPicture
	}
	offer.Picture = data
	kept, err := s.pictures.Offers.Add(owner, offer, time.Now())
	if err == nil && !kept {
		return ErrFull
	}
	return err
}

// ExpirePictures forgets what was found or uploaded too long ago.
func (s *Service) ExpirePictures() error {
	if s.pictures.Offers == nil {
		return nil
	}
	return s.pictures.Offers.Expire(time.Now().Add(-offersFor))
}

// offerOf checks a picture and describes it; false for what is none. The
// picture itself is added only where it is not on the disk.
func offerOf(data []byte, source model.PictureSource, note string) (model.Offer, bool) {
	if scan.PictureExt(data) == "" {
		return model.Offer{}, false
	}
	width, height := scan.Dimensions(data)
	return model.Offer{
		Sum: model.ContentSum(string(data)), Source: source, Note: note,
		Width: width, Height: height, Size: len(data), Thumb: scan.Small(data).Thumb,
	}, true
}

// pictureOf is the whole picture of an offer: the one kept, else read anew
// from the disk, and only if it is still the one that was shown.
func (s *Service) pictureOf(offer model.Offer) ([]byte, error) {
	if offer.Place.Rel == "" {
		return offer.Picture, nil
	}
	found, err := s.onDisk(offer)
	if err != nil {
		return nil, err
	}
	for _, data := range found {
		if model.ContentSum(string(data)) == offer.Sum && scan.PictureExt(data) != "" {
			return data, nil
		}
	}
	return nil, ErrNoOffer
}

// onDisk reads what lies at the place of an offer: a file, or the pictures
// inside a track.
func (s *Service) onDisk(offer model.Offer) ([][]byte, error) {
	if offer.Source != model.SourceEmbedded {
		data, err := scan.ReadPicture(s.folders, offer.Place)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return [][]byte{data}, err
	}

	inside, err := scan.Pictures(s.folders, offer.Place)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out [][]byte
	for _, one := range inside {
		out = append(out, one.Data)
	}
	return out, err
}

// sources names each missed service once, in a fixed order.
func sources(missed map[model.PictureSource]bool) []model.PictureSource {
	var out []model.PictureSource
	for source := range missed {
		out = append(out, source)
	}
	slices.Sort(out)
	return out
}

// extOf is the extension of a name in lower case.
func extOf(name string) string {
	at := strings.LastIndexByte(name, '.')
	if at < 0 {
		return ""
	}
	return strings.ToLower(name[at:])
}
