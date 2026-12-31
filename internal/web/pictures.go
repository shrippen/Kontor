package web

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/history"
	"kontor/internal/services/library"
)

// Choosing pictures (C-01 to C-04): the cover of an album and the picture of an
// artist share their page.
const (
	coverPagePath = "/albumcover"
	portraitPath  = "/kuenstlerbild"
	picturePath   = "/bild"

	ownerField = "von"
	pictureSum = "bild"
	wholeField = "gross" // the whole picture, not the small copy

	uploadAction = "hochladen"
	savedField   = "gespeichert" // the change written, on the address a write leads to
	coverPick    = "cover"
	discPick     = "disc." // disc.2 is the picture of the second disc
	sentField    = "fehler"

	// Values of sentField; the texts are pictures.refused.<value>.
	refusedPicture = "bild"
	refusedNothing = "wahl"
	refusedFull    = "voll"

	// pictureLimit is the most an upload may hold: a picture of 20 MB and the
	// frame of the form.
	pictureLimit = 20<<20 + 4<<10
)

// pictureData is the page of pictures to choose from.
type pictureData struct {
	library.Choice
	Album  *model.Album
	Artist *library.Artist
	Owner  string
	Base   string // the address of the page; its actions lie below
	Fronts []model.Offer
	Media  []model.Offer // for the discs: those of discs, and uploads
	Discs  []library.DiscChoice
	Fresh  bool
	Sent   string // why the last request was refused, or ""
	Undo   int64  // the change that can be taken back, or 0
	Deezer bool   // Deezer is offered: the archive did not answer
	Place  string // where the picture of an artist goes, or ""
	Saved  bool   // what was just written is in the files
	Self   string // the address that keeps saying so
	Care   *careNext
}

// Only is the one picture found, to be chosen already; "" if there are several,
// or discs, which keep theirs.
func (d pictureData) Only() string {
	var found []string
	for _, offer := range d.Fronts {
		if offer.Source != model.SourceThere {
			found = append(found, offer.Sum)
		}
	}
	if len(found) != 1 || len(d.Discs) > 0 {
		return ""
	}
	return found[0]
}

// pictureRoutes adds the pages of the pictures.
func (s *server) pictureRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+picturePath, s.picturePicture)
	mux.HandleFunc("GET "+coverPagePath+"/{folder...}", s.coverPage)
	mux.HandleFunc("POST "+coverPagePath+"-suchen/{folder...}", s.lookCover)
	mux.HandleFunc("POST "+coverPagePath+"-deezer/{folder...}", s.askDeezer)
	mux.HandleFunc("POST "+coverPagePath+"-"+uploadAction+"/{folder...}", s.uploadCover)
	mux.HandleFunc("POST "+coverPagePath+"-waehlen/{folder...}", s.pickCover)
	mux.HandleFunc("POST "+coverPagePath+"-schreiben/{folder...}", s.writeCover)
	mux.HandleFunc("GET "+portraitPath+"/{id}", s.portraitPage)
	mux.HandleFunc("POST "+portraitPath+"/{id}/suchen", s.lookPortrait)
	mux.HandleFunc("POST "+portraitPath+"/{id}/"+uploadAction, s.uploadPortrait)
	mux.HandleFunc("POST "+portraitPath+"/{id}/waehlen", s.pickPortrait)
	mux.HandleFunc("POST "+portraitPath+"/{id}/schreiben", s.writePortrait)
}

// coverPageURL is the page that chooses the cover of an album.
func coverPageURL(folder string) string { return coverPagePath + "/" + escapePath(folder) }

func portraitURL(id string) string { return portraitPath + "/" + url.PathEscape(id) }

// pictureURL is Kontor's copy of an offer: nothing is loaded from elsewhere.
func pictureURL(owner, sum string) string {
	return picturePath + "?" + url.Values{ownerField: {owner}, pictureSum: {sum}}.Encode()
}

// wholeURL is pictureURL of the picture in its full size.
func wholeURL(owner, sum string) string { return pictureURL(owner, sum) + "&" + wholeField + "=1" }

func (s *server) picturePicture(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	offer, err := s.Library.PictureData(params.Get(ownerField), params.Get(pictureSum))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// What lies on the disk is shown small only: a page waits for no disk.
	if !params.Has(wholeField) || len(offer.Picture) == 0 {
		s.picture(w, r, offer.Thumb, nil)
		return
	}
	// JPEG, PNG or WebP, checked when it was kept.
	w.Header().Set("Content-Type", http.DetectContentType(offer.Picture))
	w.Header().Set("Cache-Control", coverAge)
	w.Write(offer.Picture)
}

func (s *server) coverPage(w http.ResponseWriter, r *http.Request) {
	folder := folderOf(r)
	found, err := s.Library.Covers(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := pictureData{Choice: found.Choice, Album: &found.Album, Owner: library.AlbumOwner(folder), Base: coverPageURL(folder), Discs: found.Discs}
	for _, offer := range found.Offers {
		if !offer.Medium {
			data.Fronts = append(data.Fronts, offer)
		}
		if offer.Medium || offer.Source == model.SourceUpload {
			data.Media = append(data.Media, offer)
		}
	}
	s.pictures(w, r, folder, data)
}

func (s *server) portraitPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	found, err := s.Library.Portrait(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := pictureData{Choice: found.Choice, Artist: &found.Artist, Owner: found.Owner(), Base: portraitURL(id), Fronts: found.Offers}
	switch {
	case found.Folder != "":
		data.Place = libraryPlace(found.Folder)
	case found.Images:
		data.Place = string(model.RootArtists) + ":"
	}
	s.pictures(w, r, found.Key(), data)
}

// actionURL is where a form of the page goes: "/albumcover/A/B" + "suchen" is
// "/albumcover-suchen/A/B".
func actionURL(base, action string) string {
	if folder, ok := strings.CutPrefix(base, coverPagePath+"/"); ok {
		return coverPagePath + "-" + action + "/" + folder
	}
	return base + "/" + action
}

// pictureError says why a search or a write failed.
func pictureError(lang i18n.Lang, err error) string {
	if errors.Is(err, library.ErrNoOffer) {
		return i18n.T(lang, "pictures.changed")
	}
	if errors.Is(err, library.ErrSame) {
		return i18n.T(lang, "pictures.same")
	}
	return editError(lang, err)
}

// pictures shows the page, with the way back if the last change of the folder
// was of pictures.
func (s *server) pictures(w http.ResponseWriter, r *http.Request, folder string, data pictureData) {
	params := r.URL.Query()
	data.Fresh, data.Sent = params.Has(againField), params.Get(sentField)
	if data.Sent != refusedPicture && data.Sent != refusedNothing && data.Sent != refusedFull {
		data.Sent = ""
	}
	if folder != "" {
		lines, err := s.History.Of(folder)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if len(lines) > 0 && lines[0].Kind == model.ChangePicture && lines[0].Action == history.ActionUndo {
			data.Undo = lines[0].ID
		}
	}
	data.sayWritten(params.Get(savedField))
	var err error
	if data.Care, err = s.nextCover(&data, findingOf(params, model.HintCover)); err != nil {
		s.fail(w, r, err)
		return
	}
	data.Deezer = data.Album != nil && slices.Contains(data.Missed, model.SourceArchive) && !slices.Contains(data.Missed, model.DeezerEmpty) && !slices.Contains(data.Missed, model.DeezerBlind)
	title := "pictures.cover"
	if data.Artist != nil {
		title = "pictures.artist"
	}
	s.render(w, r, "bilder", title, data)
}

// nextCover is what follows on the page of an album's cover.
func (s *server) nextCover(data *pictureData, from model.HintKind) (*careNext, error) {
	data.Self = withFinding(data.Self, from)
	if data.Album == nil || data.Looking || data.Writing {
		return nil, nil
	}
	return s.nextCare(data.Album.Folder, from, model.HintCover)
}

// sayWritten says "saved" of the one write the address names: one that failed
// leaves the change before it to be taken back.
func (d *pictureData) sayWritten(change string) {
	d.Self = d.Base
	if change == "" {
		return
	}
	d.Self += "?" + url.Values{savedField: {change}}.Encode()
	d.Saved = !d.Writing && d.Undo != 0 && change == strconv.FormatInt(d.Undo, 10)
}

// back leads to the page after a request, or says why it was refused.
func (s *server) back(w http.ResponseWriter, r *http.Request, page string, err error) {
	switch {
	case errors.Is(err, library.ErrPicture):
		page += "?" + sentField + "=" + refusedPicture
	case errors.Is(err, library.ErrNoChoice):
		page += "?" + sentField + "=" + refusedNothing
	case errors.Is(err, library.ErrFull):
		page += "?" + sentField + "=" + refusedFull
	case errors.Is(err, library.ErrNoEdit): // written by a first click, or outdated
	case err != nil:
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, page, http.StatusSeeOther)
}

func (s *server) lookCover(w http.ResponseWriter, r *http.Request) {
	s.searchCover(w, r, library.DeezerIfNone)
}

func (s *server) askDeezer(w http.ResponseWriter, r *http.Request) {
	s.searchCover(w, r, library.DeezerAsked)
}

func (s *server) searchCover(w http.ResponseWriter, r *http.Request, deezer library.DeezerUse) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	s.back(w, r, coverPageURL(folder), s.Library.AskLook(folder, deezer))
}

func (s *server) lookPortrait(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id := r.PathValue("id")
	s.back(w, r, portraitURL(id), s.Library.AskPortraitLook(id))
}

// sentPicture reads the file of the upload form; it is kept in memory only.
// A file over the limit leads back to page with what a picture may be.
func (s *server) sentPicture(w http.ResponseWriter, r *http.Request, page string) ([]byte, bool) {
	body := r.Body
	r.Body = http.MaxBytesReader(w, body, pictureLimit)
	tooBig := page + "?" + sentField + "=" + refusedPicture

	form, err := r.MultipartReader()
	if err != nil {
		refuseUpload(w, r, body, tooBig, err)
		return nil, false
	}
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, true
		}
		if err != nil {
			refuseUpload(w, r, body, tooBig, err)
			return nil, false
		}
		if part.FormName() != pictureSum {
			continue
		}
		data, err := io.ReadAll(part)
		if err != nil {
			refuseUpload(w, r, body, tooBig, err)
			return nil, false
		}
		return data, true
	}
}

func (s *server) uploadCover(w http.ResponseWriter, r *http.Request) {
	folder := folderOf(r)
	data, ok := s.sentPicture(w, r, coverPageURL(folder))
	if !ok {
		return
	}
	if _, err := s.Library.Album(folder); err != nil {
		s.fail(w, r, err)
		return
	}
	s.back(w, r, coverPageURL(folder), s.Library.Upload(library.AlbumOwner(folder), data))
}

func (s *server) uploadPortrait(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, ok := s.sentPicture(w, r, portraitURL(id))
	if !ok {
		return
	}
	found, err := s.Library.Portrait(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.back(w, r, portraitURL(id), s.Library.Upload(found.Owner(), data))
}

func (s *server) pickCover(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	wish := library.Wish{Cover: r.PostForm.Get(coverPick), Discs: map[int]string{}}
	for name, values := range r.PostForm {
		number, ok := strings.CutPrefix(name, discPick)
		disc, err := strconv.Atoi(number)
		if ok && err == nil && disc > 0 && values[0] != "" {
			wish.Discs[disc] = values[0]
		}
	}
	s.back(w, r, coverPageURL(folder), s.Library.AskCover(folder, wish))
}

func (s *server) pickPortrait(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id := r.PathValue("id")
	sum := r.PostForm.Get(coverPick)
	if sum == "" {
		s.back(w, r, portraitURL(id), library.ErrNoChoice)
		return
	}
	s.back(w, r, portraitURL(id), s.Library.AskPortrait(id, sum))
}

func (s *server) writeCover(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	id, _ := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	from := s.heldIn(folder, "", model.HintCover) // before the write takes it out
	s.written(w, r, savedURL(coverPageURL(folder), id, from), coverPageURL(folder), s.Library.AskPictureWrite(library.AlbumOwner(folder), folder, id))
}

func (s *server) writePortrait(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id := r.PathValue("id")
	found, err := s.Library.Portrait(id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	change, _ := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	s.written(w, r, savedURL(portraitURL(id), change, ""), portraitURL(id), s.Library.AskPictureWrite(found.Owner(), found.Key(), change))
}

// savedURL is the page that says the change is written, and what follows in the
// finding it took the album out of.
func savedURL(page string, change int64, from model.HintKind) string {
	return withFinding(page+"?"+savedField+"="+strconv.FormatInt(change, 10), from)
}

// written is back after the write of a change: the page says when it is done.
func (s *server) written(w http.ResponseWriter, r *http.Request, saved, page string, err error) {
	if err == nil {
		page = saved
	}
	s.back(w, r, page, err)
}
