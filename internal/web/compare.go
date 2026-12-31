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
	"kontor/internal/services/library"
)

// The page that compares an album with its entry at MusicBrainz (T-02). The
// preview and the writing are those of the tags.
const (
	comparePath = "/abgleich/"
	askPath     = "/abgleich-holen/"
	guardPath   = "/abgleich-schutz/"
	guardName   = "schuetzen" // the tag to protect
	freeName    = "frei"      // the tag to free
	pickedField = "nimm"      // a row to take, "3" or "3.1"
	otherField  = "release"   // address or ID of another release
	clearedName = "ohne"      // a row whose box the owner cleared
	heldName    = "mit"       // a held row whose box the owner ticked
)

type compareData struct {
	Album model.Album
	library.Comparison
	Differ   []fieldRow // rows that differ
	Same     []model.FieldDiff
	Empty    bool // the form sent picked nothing
	Pickable bool // some row that differs is not protected
	Care     *careNext
	From     model.HintKind // the finding it leads on in, or ""
	Self     string         // the address of the page, with it
}

// fieldRow is one row of the table: a field, and the name a box sends.
type fieldRow struct {
	Tag, File, Is, Will string
	Pick                string
	Kept                bool
	First               bool // of its field: it has the switch
	Cleared             bool // the owner had cleared its box
	Held                bool // not picked beforehand
	Ticked              bool
}

// pickName names a row as library.ReadPicked reads it.
func pickName(field, row int) string { return strconv.Itoa(field) + "." + strconv.Itoa(row) }

func compareURL(folder string) string { return comparePath + escapePath(folder) }

func (s *server) comparePage(w http.ResponseWriter, r *http.Request) {
	folder := folderOf(r)
	entry, err := s.Library.Album(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	found, err := s.Library.Comparison(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := compareData{Album: entry.Album, Comparison: found, Empty: r.URL.Query().Has(sameKey)}
	data.Differ, data.Same = rowsOf(found.Fields)
	cleared, ticked := r.URL.Query()[clearedName], r.URL.Query()[heldName]
	for i, row := range data.Differ {
		data.Differ[i].Cleared = slices.Contains(cleared, row.Pick)
		data.Differ[i].Ticked = !data.Differ[i].Cleared && (!row.Held || slices.Contains(ticked, row.Pick))
		data.Pickable = data.Pickable || !row.Kept
	}
	data.From = findingOf(r.URL.Query(), tagHints...)
	data.Self = withFinding(compareURL(folder), data.From)
	if !found.Waiting {
		if data.Care, err = s.nextCare(folder, data.From, tagHints...); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "abgleich", "compare.title", data)
}

// rowsOf splits the fields into the rows that differ and the fields alike.
func rowsOf(fields []model.FieldDiff) (differ []fieldRow, same []model.FieldDiff) {
	join := func(values []string) string { return strings.Join(values, "; ") }
	for i, field := range fields {
		if !field.Differ {
			same = append(same, field)
			continue
		}
		for j, row := range field.Rows {
			differ = append(differ, fieldRow{Tag: field.Tag, File: row.File, Is: join(row.Is), Will: join(row.Now), Pick: pickName(i, j), Kept: field.Kept, First: j == 0, Held: row.Held})
		}
	}
	return differ, same
}

// fetchCompared queues asking MusicBrainz.
func (s *server) fetchCompared(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	s.goOn(w, r, withFinding(compareURL(folder), findingOf(r.Form, tagHints...)), s.Library.AskCompare(folder, r.PostFormValue(otherField)))
}

// keepField protects a field or frees it.
func (s *server) keepField(w http.ResponseWriter, r *http.Request) {
	// The button sends the whole table with it.
	if !readForm(w, r, editLimit) {
		return
	}
	folder := folderOf(r)
	cleared, ticked, err := s.boxes(folder, r.PostForm)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tag, guard := r.PostFormValue(guardName), library.GuardField
	if tag == "" {
		tag, guard = r.PostFormValue(freeName), library.FreeField
	}
	if err := s.Library.SetKept(folder, tag, guard); err != nil {
		s.fail(w, r, err)
		return
	}

	page := compareURL(folder)
	if len(cleared)+len(ticked) > 0 {
		page += "?" + url.Values{clearedName: cleared, heldName: ticked}.Encode()
	}
	page = withFinding(page, findingOf(r.Form, tagHints...))
	http.Redirect(w, r, page, http.StatusSeeOther)
}

// boxes are what the owner did to the ticks: cleared are the rows with a box
// that the form did not send, and those of protected fields it carried along;
// ticked are held rows he picked.
func (s *server) boxes(folder string, form url.Values) (cleared, ticked []string, err error) {
	if !form.Has(stampField) {
		return nil, nil, nil // the form had no table
	}
	found, err := s.Library.Comparison(folder)
	if err != nil {
		return nil, nil, err
	}

	cleared, ticked = form[clearedName], form[heldName]
	differ, _ := rowsOf(found.Fields)
	for _, row := range differ {
		picked := slices.Contains(form[pickedField], row.Pick)
		switch {
		case row.Kept:
		case !picked && !row.Held:
			cleared = append(cleared, row.Pick)
		case picked && row.Held:
			ticked = append(ticked, row.Pick)
		}
	}
	return cleared, ticked, nil
}

// take queues the preview of the picked rows and shows it on the tags.
func (s *server) take(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	folder := folderOf(r)
	var picked []library.Picked
	for _, text := range r.PostForm[pickedField] {
		if one, ok := library.ReadPicked(text); ok {
			picked = append(picked, one)
		}
	}
	err := s.Library.AskTake(folder, r.PostForm.Get(stampField), picked)
	if errors.Is(err, library.ErrSame) {
		http.Redirect(w, r, withFinding(compareURL(folder)+"?"+sameKey, findingOf(r.PostForm, tagHints...)), http.StatusSeeOther)
		return
	}
	s.toEdit(w, r, folder, err)
}

// compareError says why MusicBrainz was asked in vain.
func compareError(lang i18n.Lang, err error) problemText {
	if errors.Is(err, library.ErrNoEntry) {
		return problemText{Said: i18n.T(lang, "compare.gone")}
	}
	if p := plainErr(lang, err); p.Known() {
		return led("compare.failed", p)
	}
	return problemText{Said: i18n.T(lang, "compare.failed"), Original: err.Error()}
}
