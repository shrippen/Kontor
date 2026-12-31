package web

import (
	"cmp"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/services/albumcare"
)

// Albums that are there twice (Z-08): looked for from the page of the doubles,
// picked on the page of a run, seen once more, then removed by it.
const (
	twiceAskPath = doublesPath + "/alben"
	twiceRunPath = manyPath + "/doppelte"
	pairField    = "paar"  // + its number
	pickGone     = "gehen" // the proposed one goes
	pickSwap     = "tauschen"
	albumKey     = "album" // the album whose pairs alone are wanted
	unsureField  = "offen" // the page of the albums without a proposal
)

// pairRow is a pair of the preview with its number.
type pairRow struct {
	Index int
	albumcare.Pair
}

// sides of the two, as the head of the table names them.
func (p pairRow) sides() (gone, stays string) {
	if p.Ahead() {
		return "twice.side.goes", "twice.side.stays"
	}
	return "twice.side.one", "twice.side.two"
}

// hearTwice is the list of the titles of a pair, each in both versions.
type hearTwice struct {
	Queue string
	Rows  []heardTwice
}

type heardTwice struct {
	Title       string
	Gone, Stays int // in the queue
	Louder      float64
	Known       bool
}

// Hear has the versions of each title beside each other in the queue, as one
// group: from one to the other the place is kept.
func (p pairRow) Hear(lang i18n.Lang) hearTwice {
	gone, stays := p.sides()
	list := playing{Key: twiceRunPath + "#" + strconv.Itoa(p.Index), Title: p.Gone.Title, Artist: p.Gone.Artist, Link: manyPath}
	var out hearTwice
	for n, title := range p.Titles {
		row := heardTwice{Title: title.Title, Gone: len(list.Tracks), Louder: title.Louder, Known: title.Known}
		for _, version := range []struct {
			albumcare.Version
			side string
		}{{title.Gone, gone}, {title.Stays, stays}} {
			track := soundOf(musicTonePath, url.Values{folderParam: {version.Folder}}, version.Track)
			track.Group, track.Version = strconv.Itoa(n), i18n.T(lang, version.side)
			track.Cover = coverPath(version.Folder) // the bar shows none that is not there
			list.Tracks = append(list.Tracks, track)
		}
		row.Stays = row.Gone + 1
		out.Rows = append(out.Rows, row)
	}
	out.Queue = list.json()
	return out
}

func pairRows(all []albumcare.Pair, page int) []pairRow {
	out := make([]pairRow, 0, manyRows)
	for i, pair := range partOf(all, page) {
		out = append(out, pairRow{Index: page*manyRows + i, Pair: pair})
	}
	return out
}

// askTwice looks for all; from the finding of one album the page then shows
// that one's pairs.
func (s *server) askTwice(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := s.AlbumCare.AskTwice(); err != nil {
		s.fail(w, r, err)
		return
	}
	at := manyPath
	if album := r.PostFormValue(albumKey); album != "" {
		at += "?" + url.Values{albumKey: {album}}.Encode()
	}
	http.Redirect(w, r, at, http.StatusSeeOther)
}

// focusTwice keeps of a search only what names the album. The pairs keep their
// numbers, by which they are picked.
func focusTwice(data *manyData, album string) {
	of := func(side albumcare.Side) bool { return slices.Contains(side.Folders, album) }
	var twins []pairRow
	for i, pair := range data.Pairs {
		if of(pair.Gone) || of(pair.Stays) {
			twins = append(twins, pairRow{Index: i, Pair: pair})
		}
	}
	other := func(u albumcare.Unsure) bool { return !slices.Contains(u.Folders, album) }
	data.Only, data.Twins, data.Parts = album, twins, 1
	data.Unsure = slices.DeleteFunc(slices.Clone(data.Unsure), other)
	data.Barred, data.BarredParts, data.Earlier, data.Later = data.Unsure, 1, "", ""
	data.BarredOpen = true
}

// removeTwice asks once more about the picked albums; only that form, sent with
// confirm, queues the run.
func (s *server) removeTwice(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	picks, fields := pickedPairs(r.PostForm)
	if r.PostFormValue(confirmField) == confirmed {
		s.toMany(w, r, s.AlbumCare.AskRemove(id, picks))
		return
	}

	removals, left, err := s.AlbumCare.Chosen(id, picks)
	if err == nil && len(removals) == 0 {
		err = albumcare.ErrNonePicked
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ask := question{Title: say{Key: "twice.confirm.title"}, Text: many("twice.confirm.count", len(removals)),
		Warn: []said{say{Key: "twice.confirm.warn"}}, Action: twiceRunPath, Leave: manyPath, Risk: riskTrash,
		Fields: append(fields, formValue{changeField, strconv.FormatInt(id, 10)}), Yes: "twice.yes", Safe: "twice.safe"}
	for _, one := range removals {
		names, stay := goneRows(one)
		ask.Names, ask.Stay = append(ask.Names, names...), append(ask.Stay, stay...)
	}
	for _, skip := range left {
		ask.Stay = append(ask.Stay, named{From: libraryPlace(skip.Folder), More: say{Key: "many.why." + string(skip.Why)}})
	}
	s.render(w, r, "durchgang", "many.title", manyData{Ask: &ask})
}

// goneRows are the folders a removal takes, each with what goes along, and what
// stays beside them.
func goneRows(one albumcare.Removal) (goes, stays []named) {
	along := map[string]string{}
	for _, beside := range one.Gone.Beside {
		if beside.Whole {
			along[beside.Folder] = strings.Join(beside.Names, ", ")
			continue
		}
		for _, name := range beside.Names {
			stays = append(stays, named{From: libraryPlace(path.Join(beside.Folder, name)), More: say{Key: "twice.confirm.left"}})
		}
	}
	for _, folder := range one.Gone.Goes {
		more := say{Key: "twice.confirm.stays", Args: []any{one.Stays.Folders[0]}}
		if names := along[folder]; names != "" {
			more = say{Key: "twice.confirm.whole", Args: []any{one.Stays.Folders[0], names}}
		}
		goes = append(goes, named{Name: one.Gone.Title, From: libraryPlace(folder), More: more})
	}
	return goes, stays
}

// pickedPairs reads the picked pairs of a form, and keeps its fields for the next.
func pickedPairs(form url.Values) (picks []albumcare.Pick, fields []formValue) {
	// Pairs are numbered from 0 and at most those of one page are sent.
	for name := range form {
		number, ok := cutNumber(name, pairField)
		if !ok {
			continue
		}
		value := form.Get(name)
		if value != pickGone && value != pickSwap {
			continue
		}
		picks = append(picks, albumcare.Pick{Pair: number, Swap: value == pickSwap})
	}
	slices.SortFunc(picks, func(a, b albumcare.Pick) int { return cmp.Compare(a.Pair, b.Pair) })
	for _, pick := range picks {
		value := pickGone
		if pick.Swap {
			value = pickSwap
		}
		fields = append(fields, formValue{pairField + strconv.Itoa(pick.Pair), value})
	}
	return picks, fields
}

func cutNumber(name, prefix string) (int, bool) {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil
}
