package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
)

// Names of the fields of the form that edits tags: "a.GENRE" is a tag of the
// album, "t.3.TITLE" one of the fourth track.
const (
	albumField = "a."
	trackField = "t."
	mixedField = "gemischt." // the tracks differ in this tag of the album
	clearField = "leeren"
	newName    = "neu.name"
	newValue   = "neu.wert"
)

// editLimit is the most the form may hold: every tag of an album with some
// hundred tracks.
const editLimit = 8 << 20

// sameKey in the address says the form that was sent changed nothing.
const sameKey = "gleich"

// sharedKey says the preview is one disc's, written only with the others.
const sharedKey = "geteilt"

type editData struct {
	Album model.Album
	Form  library.Form
	Edit  library.Edit
	Same  bool // the form sent changed nothing
	Fresh bool // the form is shown although there is a preview

	Shared bool // not written: the other discs go with it

	Unread bool // written, but the page does not show it yet

	Heads []string // the tags each track has a field for
	Odd   bool     // some track has further tags of its own
	Care  *careNext
	Self  string // the address of the page that keeps saying what follows
}

// editPage shows the tags of an album to change, or the preview (T-01).
func (s *server) editPage(w http.ResponseWriter, r *http.Request) {
	folder := folderOf(r)
	// The job first: one that ends meanwhile must not leave the old tags here.
	edit, err := s.Library.Editing(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	entry, err := s.Library.Album(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	form, err := s.Library.Form(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	params := r.URL.Query()
	data := editData{Album: entry.Album, Form: form, Edit: edit, Same: params.Has(sameKey), Fresh: params.Has("neu"), Shared: params.Has(sharedKey)}
	data.Unread = errors.Is(edit.Failed, library.ErrUnread)
	for _, track := range form.Tracks {
		data.Odd = data.Odd || len(track.More) > 0
		if len(data.Heads) > 0 {
			continue
		}
		for _, field := range track.Fields {
			data.Heads = append(data.Heads, field.Name)
		}
	}
	if err := s.nextEdit(&data, model.HintKind(params.Get(savedField))); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "tags", "edit.title", data)
}

// edit queues the preview of what the form asks for.
func (s *server) edit(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	folder := folderOf(r)
	err := s.Library.AskEdit(folder, wantedFrom(r.PostForm))
	if errors.Is(err, library.ErrSame) {
		http.Redirect(w, r, editURL(folder)+"?"+sameKey, http.StatusSeeOther)
		return
	}
	s.toEdit(w, r, folder, err)
}

// write queues writing the preview.
func (s *server) write(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	// Asked before the write takes the album off the list.
	after := s.afterWrite(folder)
	id, _ := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	err := s.Library.AskWrite(folder, id)
	if errors.Is(err, library.ErrNoEdit) {
		err = nil // written by a first click, or outdated: the page shows where it stands
	}
	if errors.Is(err, library.ErrSharedValue) {
		http.Redirect(w, r, editURL(folder)+"?"+sharedKey, http.StatusSeeOther)
		return
	}
	s.goOn(w, r, after, err)
}

// nextEdit tells what follows on the page of the tags; written is the finding
// the album was in when its tags were written, as the address says.
func (s *server) nextEdit(data *editData, written model.HintKind) (err error) {
	kinds := tagHints
	data.Self = editURL(data.Album.Folder)
	if slices.Contains(tagHints, written) {
		data.Self += "?" + url.Values{savedField: {string(written)}}.Encode()
		kinds = []model.HintKind{written}
	}
	if data.Edit.Waiting {
		return nil
	}
	done := len(kinds) == 1 && data.Edit.Failed == nil && data.Edit.Planned == 0
	data.Care, err = s.nextCare(data.Album.Folder, done, kinds...)
	return err
}

// afterWrite is the page of the tags, which says what follows if the album is
// in a finding now.
func (s *server) afterWrite(folder string) string {
	hints, err := s.Library.Hints()
	if err != nil {
		return editURL(folder) // without what follows
	}
	for _, kind := range tagHints {
		if _, holds := followers(hints, kind, folder); holds {
			return editURL(folder) + "?" + url.Values{savedField: {string(kind)}}.Encode()
		}
	}
	return editURL(folder)
}

func (s *server) toEdit(w http.ResponseWriter, r *http.Request, folder string, err error) {
	s.goOn(w, r, editURL(folder), err)
}

// wantedFrom reads the fields of the form.
func wantedFrom(form url.Values) library.Wanted {
	want := library.Wanted{Stamp: form.Get(stampField), Album: map[string]string{}, Clear: form[clearField], New: library.Field{Name: form.Get(newName), Value: form.Get(newValue)}, Tracks: map[int]map[string]string{}}
	for field := range form {
		if name, ok := strings.CutPrefix(field, albumField); ok {
			// A field that says the tracks differ is sent empty: no wish.
			if text := form.Get(field); text != "" || !form.Has(mixedField+name) {
				want.Album[name] = text
			}
			continue
		}
		rest, ok := strings.CutPrefix(field, trackField)
		if !ok {
			continue
		}
		at, name, _ := strings.Cut(rest, ".")
		i, err := strconv.Atoi(at)
		if err != nil {
			continue
		}
		if want.Tracks[i] == nil {
			want.Tracks[i] = map[string]string{}
		}
		want.Tracks[i][name] = form.Get(field)
	}
	return want
}

// editURL is the page that edits the tags of an album.
func editURL(folder string) string { return "/tags/" + escapePath(folder) }

// tagLabel names a tag as people say it, else as the files do.
func tagLabel(lang i18n.Lang, name string) string {
	key := "edit.tag." + name
	if label := i18n.T(lang, key); label != key {
		return label
	}
	return name
}

// editError says what went wrong with an edit in the owner's language, if
// it is about the edit and not the disk.
func editError(lang i18n.Lang, err error) string {
	var unfit *change.UnfitError
	var kept *change.KeptError
	switch {
	case errors.As(err, &kept):
		return keptText(lang, model.Misnamed{File: kept.File, Format: kept.Format})
	case errors.As(err, &unfit) && unfit.Tag == "":
		return i18n.T(lang, "edit.format", unfit.File)
	case errors.As(err, &unfit):
		return i18n.T(lang, "edit.odd", unfit.File, unfit.Tag)
	case errors.Is(err, library.ErrStale), errors.Is(err, change.ErrChanged):
		return i18n.T(lang, "edit.stale")
	case errors.Is(err, lyrics.ErrUnclear):
		return lyricsError(lang, err)
	case errors.Is(err, albumcare.ErrOtherDisc):
		return i18n.T(lang, "loud.other.held")
	case errors.Is(err, jobs.ErrGivenUp):
		return i18n.T(lang, "job.givenup")
	case errors.Is(err, change.ErrEnding):
		return i18n.T(lang, "edit.ending")
	case errors.Is(err, library.ErrSame):
		return i18n.T(lang, "edit.same")
	}
	return err.Error()
}
