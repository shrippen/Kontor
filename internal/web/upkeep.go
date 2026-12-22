package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
)

// upkeepRows is how many albums of one kind the maintenance page lists at once.
const upkeepRows = 200

// finding is one kind of maintenance with how many albums need it.
type finding struct {
	Kind  model.HintKind
	Count int
}

type upkeepData struct {
	Albums   int // with at least one hint
	Hints    int
	Checked  int // audio files checked for damage, of Files
	Files    int
	Findings []finding
	Kind     model.HintKind // the kind listed below, or ""
	Rows     []model.Hint
	More     string // link to the next rows, or ""
}

// upkeep shows what the albums need (L-09): one finding per kind, and the
// albums of the kind picked with ?art=.
func (s *server) upkeep(w http.ResponseWriter, r *http.Request) {
	hints, err := s.library.Hints()
	if err != nil {
		s.fail(w, err)
		return
	}

	byKind := map[model.HintKind][]model.Hint{}
	albums := map[string]bool{}
	for _, h := range hints {
		byKind[h.Kind] = append(byKind[h.Kind], h)
		if h.Kind != model.HintBare { // a folder without music is no album
			albums[h.Card.Folder] = true
		}
	}
	data := upkeepData{Albums: len(albums), Hints: len(hints)}
	if data.Checked, data.Files, err = s.library.Checked(); err != nil {
		s.fail(w, err)
		return
	}
	for _, kind := range model.HintKinds {
		if n := len(byKind[kind]); n > 0 {
			data.Findings = append(data.Findings, finding{Kind: kind, Count: n})
		}
	}

	kind := model.HintKind(r.URL.Query().Get("art"))
	rows := byKind[kind]
	if len(rows) == 0 {
		s.render(w, r, "wartung", "nav.upkeep", data)
		return
	}
	// By folder; the copies of one release stand together.
	slices.SortFunc(rows, func(a, b model.Hint) int {
		if kind == model.HintTwin || kind == model.HintClash {
			return cmp.Or(strings.Compare(a.Card.ReleaseID, b.Card.ReleaseID), strings.Compare(a.Card.Folder, b.Card.Folder))
		}
		return strings.Compare(a.Card.Folder, b.Card.Folder)
	})
	start, _ := strconv.Atoi(r.URL.Query().Get("ab"))
	start = min(max(start, 0), len(rows))
	end := min(start+upkeepRows, len(rows))
	data.Kind, data.Rows = kind, rows[start:end]
	if end < len(rows) {
		data.More = "/wartung?art=" + string(kind) + "&ab=" + strconv.Itoa(end) + "#liste"
	}
	s.render(w, r, "wartung", "nav.upkeep", data)
}
