package library

import (
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strconv"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// The covers of an album: the one of the album (C-01) and those of its discs
// (C-04), written as cover.* and disc<N>.* in its folder.

// DiscChoice is a disc of an album of several, and the offer its pictures
// suggest.
type DiscChoice struct {
	Disc    int
	Suggest string // sum, "" if it is not clear which
}

// Covers is what the cover page of an album shows.
type Covers struct {
	Album model.Album
	Choice
	Discs []DiscChoice // only of an album of several discs
}

// Wish is what the owner picked: the sum of the cover, and of discs.
type Wish struct {
	Cover string
	Discs map[int]string
}

// What starts the names of the pictures of an album and of an artist.
const (
	albumOwner  = "album:"
	artistOwner = "artist:"
)

// AlbumOwner names the pictures of an album.
func AlbumOwner(folder string) string { return albumOwner + folder }

// Covers returns the cover page of an album.
func (s *Service) Covers(folder string) (Covers, error) {
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return Covers{}, err
	}
	choice, err := s.choice(AlbumOwner(folder), folder)
	if err != nil {
		return Covers{}, err
	}
	out := Covers{Album: entry.Album, Choice: choice}
	for _, disc := range discsOf(entry) {
		out.Discs = append(out.Discs, DiscChoice{Disc: disc, Suggest: suggested(choice.Offers, disc)})
	}
	return out, nil
}

// discsOf are the discs of an album of several, else none. A folder of one disc
// of several ("CD2") is one of them.
func discsOf(entry model.Entry) []int {
	several := false
	discs := map[int]bool{}
	for _, track := range entry.Tracks {
		if track.Disc > 0 {
			discs[track.Disc] = true
		}
		total := track.Tags[model.TagDiscTotal]
		several = several || track.Disc > 1 || len(total) > 0 && total[0] != "1" && total[0] != ""
	}
	if !several {
		return nil
	}
	return slices.Sorted(maps.Keys(discs))
}

// suggested is the one picture of the archive whose comment names the disc, if
// there is exactly one.
func suggested(offers []model.Offer, disc int) string {
	sum := ""
	for _, offer := range offers {
		if !offer.Medium || offer.Disc != disc {
			continue
		}
		if sum != "" {
			return ""
		}
		sum = offer.Sum
	}
	return sum
}

// DeezerUse says when a search asks Deezer.
type DeezerUse int

const (
	DeezerIfNone DeezerUse = iota // if the archive has no cover
	DeezerAsked                   // whatever the archive says
)

// AskLook queues a search for covers of an album.
func (s *Service) AskLook(folder string, deezer DeezerUse) error {
	if s.pictures.Offers == nil {
		return ErrNoOffer
	}
	entry, err := s.albums.Entry(folder)
	if err != nil {
		return err
	}
	return s.queueLook(AlbumOwner(folder), func(ctx context.Context) error { return s.lookAlbum(ctx, entry, deezer) })
}

// queueLook queues a search unless one of this owner is under way.
func (s *Service) queueLook(owner string, run func(context.Context) error) error {
	if s.pictures.Looks.Busy(runLook, owner) {
		return nil
	}
	return s.pictures.Looks.Add(jobs.Job{Kind: runLook, Key: owner, Run: run})
}

// AskCover queues the preview of the pictures picked for an album.
func (s *Service) AskCover(folder string, wish Wish) error {
	entry, err := s.editable(folder)
	if err != nil {
		return err
	}
	if wish.Cover == "" && len(wish.Discs) == 0 {
		return ErrNoChoice
	}
	picked := map[string]model.Offer{}
	for _, sum := range append(slices.Collect(maps.Values(wish.Discs)), wish.Cover) {
		if sum == "" {
			continue
		}
		if picked[sum], err = s.pictures.Offers.Get(AlbumOwner(folder), sum); err != nil {
			return err
		}
	}
	return s.edits.queue.Add(jobs.Job{Kind: runPictures, Key: folder, Run: func(ctx context.Context) error {
		return s.previewCover(ctx, entry, wish, picked)
	}})
}

// previewCover plans on the files as they are now.
func (s *Service) previewCover(ctx context.Context, entry model.Entry, wish Wish, picked map[string]model.Offer) error {
	folder := entry.Album.Folder
	found, err := scan.Here(s.folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return err
	}
	pictures := plan.Pictures{Title: entry.Album.HistoryName(), Folder: folder}

	// put names the new file of a picture and notes what it takes the place of.
	put := func(sum, stem string, replaced func(name string) bool) error {
		data, err := s.pictureOf(picked[sum])
		if err != nil {
			return err
		}
		place := model.Place{Root: model.RootLibrary, Rel: path.Join(folder, stem+scan.PictureExt(data))}
		pictures.New = append(pictures.New, plan.Picture{Place: place, Content: string(data)})
		for _, file := range found.Others {
			if !replaced(file.Name) {
				continue
			}
			if err := s.setAside(&pictures, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, file.Name)}); err != nil {
				return err
			}
		}
		return nil
	}

	if wish.Cover != "" {
		isCover := func(name string) bool { return model.CoverRank(name) >= 0 }
		if err := put(wish.Cover, model.CoverStem, isCover); err != nil {
			return err
		}
		if err := s.strip(ctx, &pictures, checks.Entry(found)); err != nil {
			return err
		}
	}
	for _, disc := range slices.Sorted(maps.Keys(wish.Discs)) {
		ofDisc := func(name string) bool {
			n, ok := model.DiscPicture(name)
			return ok && n == disc
		}
		if err := put(wish.Discs[disc], model.DiscStem+strconv.Itoa(disc), ofDisc); err != nil {
			return err
		}
	}

	return s.previewSwap(pictures)
}

// previewSwap stores the preview. A track that cannot be written keeps its
// picture: a cover file needs no change to it.
func (s *Service) previewSwap(pictures plan.Pictures) error {
	for {
		planned, err := plan.Swap(pictures, time.Now())
		if err != nil {
			return err
		}
		_, err = s.edits.changes.Preview(planned, model.OriginOwner)
		file, ok := unwritten(err)
		if !ok {
			return err
		}

		before := len(pictures.Strip)
		pictures.Strip = slices.DeleteFunc(pictures.Strip, func(k plan.Kept) bool { return path.Base(k.Place.Rel) == file })
		if len(pictures.Strip) == before {
			return err
		}
	}
}

// unwritten names the file the preview would not write into.
func unwritten(err error) (string, bool) {
	if unfit, ok := errors.AsType[*change.UnfitError](err); ok {
		return unfit.File, true
	}
	if kept, ok := errors.AsType[*change.KeptError](err); ok {
		return kept.File, true
	}
	if ending, ok := errors.AsType[*change.EndingError](err); ok {
		return ending.File, true
	}
	return "", false
}

// setAside notes a picture that goes to the trash.
func (s *Service) setAside(pictures *plan.Pictures, place model.Place) error {
	sum, err := scan.SumAt(s.folders, place)
	if err != nil {
		return err
	}
	pictures.Old = append(pictures.Old, plan.Kept{Place: place, Sum: sum})
	return nil
}

// strip has the tracks lose their embedded picture if tidy says so (E-18) and
// each has the very same one: any other would be lost.
func (s *Service) strip(ctx context.Context, pictures *plan.Pictures, entry model.Entry) error {
	if !s.pictures.Tidy {
		return nil
	}
	var same string
	var tracks []model.Track
	for _, track := range entry.Tracks {
		if track.Pictures == 0 {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		inside, err := scan.Pictures(s.folders, track.Place)
		if err != nil {
			return err
		}
		if len(inside) != 1 || same != "" && same != model.ContentSum(string(inside[0].Data)) {
			return nil
		}
		same = model.ContentSum(string(inside[0].Data))
		tracks = append(tracks, track.Track)
	}

	for _, track := range tracks {
		sum, err := scan.SumAt(s.folders, track.Place)
		if err != nil {
			return err
		}
		pictures.Strip = append(pictures.Strip, plan.Kept{Place: track.Place, Sum: sum})
	}
	return nil
}

// AskPictureWrite queues writing the preview the page showed, of the changes of
// folder and the pictures of owner.
func (s *Service) AskPictureWrite(owner, folder string, id int64) error {
	if s.edits.queue == nil || !s.edits.queue.Serving() {
		return ErrReadOnly
	}
	planned, err := s.edits.changes.PlannedPictures(folder)
	if err != nil {
		return err
	}
	if id == 0 || planned.ID != id {
		return ErrNoEdit
	}
	return jobs.AddData(s.edits.queue, runPictures, folder, writing{Change: id, Owner: []byte(owner)}, s.pictureWork)
}

// pictureRun writes a preview of pictures and forgets those offered.
func (s *Service) pictureRun(owner string, id int64) func(context.Context) error {
	return func(context.Context) error {
		// A second click, a job repeated after a restart, or one whose change
		// the repair applied: nothing to write, but the offers may be there.
		done, err := s.edits.changes.Get(id)
		if err != nil {
			return err
		}
		if done.State == model.StateApplied {
			return s.pictures.Offers.Drop(owner)
		}
		if err := s.Written(id, s.edits.changes.Apply(id)); err != nil {
			return err
		}
		return s.pictures.Offers.Drop(owner)
	}
}
