package web

import (
	"cmp"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/services/library"
)

// Albums that are there twice (Z-08): looked for from the page of the doubles,
// picked on the page of a run, seen once more, then removed by it.
const (
	twiceAskPath  = doublesPath + "/alben"
	twiceRunPath  = manyPath + "/doppelte"
	pairField     = "paar"  // + its number
	pickGone      = "gehen" // the proposed one goes
	pickSwap      = "tauschen"
	changeIDField = "change"
	unsureField   = "offen" // the page of the albums without a proposal
)

// pairRow is a pair of the preview with its number.
type pairRow struct {
	Index int
	library.Pair
}

func pairRows(all []library.Pair, page int) []pairRow {
	out := make([]pairRow, 0, manyRows)
	for i, pair := range partOf(all, page) {
		out = append(out, pairRow{Index: page*manyRows + i, Pair: pair})
	}
	return out
}

func (s *server) askTwice(w http.ResponseWriter, r *http.Request) {
	s.toMany(w, r, s.library.AskTwice())
}

// removeTwice asks once more about the picked albums; only that form, sent with
// confirm, queues the run.
func (s *server) removeTwice(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue(changeIDField), 10, 64)
	picks, fields := pickedPairs(r.PostForm)
	if r.PostFormValue("confirm") == confirmed {
		s.toMany(w, r, s.library.AskRemove(id, picks))
		return
	}

	removals, left, err := s.library.Chosen(id, picks)
	if err == nil && len(removals) == 0 {
		err = library.ErrNonePicked
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	ask := question{Title: say{Key: "twice.confirm.title"}, Text: many("twice.confirm.count", len(removals)),
		Warn: []said{say{Key: "twice.confirm.warn"}}, Action: twiceRunPath, Leave: manyPath, Risk: riskTrash,
		Fields: append(fields, formValue{changeIDField, strconv.FormatInt(id, 10)}), Yes: "twice.yes", Safe: "twice.safe"}
	for _, one := range removals {
		for _, folder := range one.Gone.Goes {
			more := say{Key: "twice.confirm.stays", Args: []any{one.Stays.Folders[0]}}
			if one.Gone.Whole && len(one.Gone.Loose) > 0 {
				more = say{Key: "twice.confirm.whole", Args: []any{one.Stays.Folders[0], strings.Join(one.Gone.Loose, ", ")}}
			}
			ask.Names = append(ask.Names, named{Name: one.Gone.Title, From: libraryPlace(folder), More: more})
		}
		if !one.Gone.Whole && len(one.Gone.Loose) > 0 {
			above := path.Dir(one.Gone.Goes[0])
			for _, name := range one.Gone.Loose {
				ask.Stay = append(ask.Stay, named{From: libraryPlace(path.Join(above, name)), More: say{Key: "twice.confirm.left"}})
			}
		}
	}
	for _, skip := range left {
		ask.Stay = append(ask.Stay, named{From: libraryPlace(skip.Folder), More: say{Key: "many.why." + string(skip.Why)}})
	}
	s.render(w, r, "durchgang", "many.title", manyData{Ask: &ask})
}

// pickedPairs reads the picked pairs of a form, and keeps its fields for the next.
func pickedPairs(form url.Values) (picks []library.Pick, fields []formValue) {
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
		picks = append(picks, library.Pick{Pair: number, Swap: value == pickSwap})
	}
	slices.SortFunc(picks, func(a, b library.Pick) int { return cmp.Compare(a.Pair, b.Pair) })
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
