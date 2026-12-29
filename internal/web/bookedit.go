package web

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// The page that changes a book on the shelf: a form, then its preview.
const (
	// bookEditLimit is the most the fields may hold, beside the picture.
	bookEditLimit = 256 << 10
	// The radios and the file of the cover.
	coverChoice = "bild"
	coverFile   = "datei"
	// The boxes: the files are one book; a guessed field goes into the tags.
	oneBook     = "einbuch"
	adoptSuffix = "_tags"
)

func bookEditPath(library, folder string) string {
	return shelfPath(library) + "/bearbeiten/" + escapePath(folder)
}

type bookEditData struct {
	bookcare.Editing
	Library, Folder string
	Write           string            // where the preview is carried out
	Inputs          map[string]string // by the names of the form
	Steps           []change.StepView // of the preview
	Originals       int
	NewCover        bool // the preview writes a cover
	DropsImages     bool // and takes the pictures out of the audio files
	DropsTwins      bool // and what other programs keep for series and part
	Misplaced       bool // the folder does not fit the path rules
	Refused         string
	FailWhy         string // of Failed, where the page has words for it
}

// bookEditRefused are the reasons a request is refused for that the page explains.
var bookEditRefused = map[string]error{"aus": books.ErrReadOnly, "laeuft": books.ErrNotNow, "anders": books.ErrChanged, "angaben": books.ErrDraft,
	"reihe": books.ErrSeries, "vorschau": books.ErrNoPlan, "voll": jobs.ErrFull, "bild": bookcare.ErrPicture,
	"ohne": bookcare.ErrNoPicture, "einbuch": books.ErrMixed, "serie": bookcare.ErrSeveral,
	"teile": bookcare.ErrPartList}

// failedWhy names why a job failed, or "" for an error the page tells as is.
func failedWhy(err error) string {
	switch {
	case bookcare.Mixed(err):
		return "mixed"
	case bookcare.Unchanged(err):
		return "same"
	case errors.Is(err, books.ErrChanged), errors.Is(err, change.ErrChanged):
		return "changed"
	case errors.Is(err, bookcare.ErrPicture):
		return "picture"
	case errors.Is(err, bookcare.ErrSeveral):
		return "series"
	case errors.Is(err, books.ErrASIN):
		return "asin"
	}
	return ""
}

func (s *server) bookEditPage(w http.ResponseWriter, r *http.Request) {
	library, folder := r.PathValue("library"), folderOf(r)
	now, err := s.care.Editing(library, folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := bookEditData{Editing: now, Library: library, Folder: folder, Inputs: map[string]string{},
		Write: shelfPath(library) + "/schreiben/" + escapePath(folder)}
	for input, field := range bookInputs {
		data.Inputs[input] = now.Fields[field]
	}
	if why := r.URL.Query().Get(whyField); bookEditRefused[why] != nil {
		data.Refused = why
	}
	if now.Failed != nil {
		data.FailWhy = failedWhy(now.Failed)
	}
	data.showPreview()

	hints, err := s.care.HintsOf(library, folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Misplaced = slices.Contains(hints, model.BookHintFolder)
	s.showBooks(w, r, "buchaenderung", "bookedit.title", data)
}

// GuessedTitle says whether the title is only guessed from the folder.
func (d bookEditData) GuessedTitle() bool { return d.Book.TitleFrom == model.FromFolder }

// GuessedAuthors is the same of the authors.
func (d bookEditData) GuessedAuthors() bool { return d.Book.AuthorFrom == model.FromFolder }

// Adopts says whether the box of a guessed field is ticked.
func (d bookEditData) Adopts(field books.BookField) bool { return slices.Contains(d.Adopt, field) }

// showPreview lists what the planned change does.
func (d *bookEditData) showPreview() {
	if d.Planned == nil {
		return
	}
	d.Steps, d.Originals = change.Originals(change.View(*d.Planned))
	// The note is of the tracks of an album.
	for i := range d.Steps {
		d.Steps[i].KeepsImages = false
	}
	for _, step := range d.Planned.Steps {
		d.NewCover = d.NewCover || step.Kind == model.StepWrite && model.IsCover(step.To.Rel)
		d.DropsImages = d.DropsImages || step.Images == model.ImagesDrop
		// A copy names the series only where it or the part changes.
		_, series := step.After[model.TagSeries]
		d.DropsTwins = d.DropsTwins || series
	}
}

func (s *server) askBookEdit(w http.ResponseWriter, r *http.Request) {
	library, folder := r.PathValue("library"), folderOf(r)
	want, ok := s.sentBookEdit(w, r, bookEditPath(library, folder))
	if !ok {
		return
	}
	s.toBookEdit(w, r, library, folder, s.care.AskEdit(library, folder, want))
}

// sentBookEdit reads the form; the picture is kept in memory only.
func (s *server) sentBookEdit(w http.ResponseWriter, r *http.Request, page string) (want bookcare.Wanted, ok bool) {
	body := r.Body
	r.Body = http.MaxBytesReader(w, body, pictureLimit+bookEditLimit)
	if err := r.ParseMultipartForm(pictureLimit + bookEditLimit); err != nil {
		if _, big := errors.AsType[*http.MaxBytesError](err); !big {
			refuseForm(w, r, err)
			return want, false
		}
		// The browser reads no answer before it has sent everything.
		_, _ = io.Copy(io.Discard, body)
		http.Redirect(w, r, page+"?"+whyField+"=bild", http.StatusSeeOther)
		return want, false
	}

	want = bookcare.Wanted{Seen: r.PostFormValue("gesehen"), Fields: books.Edits{}, Cover: bookcare.CoverSource(r.PostFormValue(coverChoice))}
	for input, field := range bookInputs {
		if !r.PostForm.Has(input) {
			// Locked fields are not sent, and stay.
			if field == books.FieldSeries || field == books.FieldPart {
				continue
			}
			refuse(w, r, http.StatusBadRequest, errForm)
			return want, false
		}
		want.Fields[field] = strings.ReplaceAll(r.PostFormValue(input), "\r\n", "\n")
		if r.PostForm.Has(input + adoptSuffix) {
			want.Adopt = append(want.Adopt, field)
		}
	}
	want.One = r.PostForm.Has(oneBook)
	file, _, err := r.FormFile(coverFile)
	if errors.Is(err, http.ErrMissingFile) {
		return want, true
	}
	if err != nil {
		s.fail(w, r, err)
		return want, false
	}
	defer file.Close()
	if want.Picture, err = io.ReadAll(file); err != nil {
		s.fail(w, r, err)
		return want, false
	}
	// A file that was picked counts, unless Audible's was asked for.
	if want.Cover == bookcare.CoverKept {
		want.Cover = bookcare.CoverUploaded
	}
	return want, true
}

func (s *server) writeBookEdit(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	library, folder := r.PathValue("library"), folderOf(r)
	id, _ := strconv.ParseInt(r.PostFormValue("change"), 10, 64) // 0 is no preview
	s.toBookEdit(w, r, library, folder, s.care.AskWrite(library, folder, id))
}

// toBookEdit leads back to the page once something is asked for, or was refused.
// Why nothing of a book may change the page says anyway.
func (s *server) toBookEdit(w http.ResponseWriter, r *http.Request, library, folder string, err error) {
	if _, unfit := errors.AsType[bookcare.FixSkip](err); unfit {
		err = nil
	}
	s.leadBack(w, r, bookEditPath(library, folder), map[string][]string{}, refusals{whyField, bookEditRefused}, err)
}

func (s *server) bookEditCover(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w, r)
		return
	}
	picture, err := s.care.PreviewCover(r.PathValue("library"), id)
	s.picture(w, r, picture, err)
}
