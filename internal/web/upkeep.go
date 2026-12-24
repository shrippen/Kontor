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
	Folders  int // without music
	Checked  int // audio files checked for damage, of Files
	Files    int
	Findings []finding
	Kind     model.HintKind // the kind listed below, or ""
	Rows     []model.Hint
	More     string // link to the next rows, or ""
	Unread   unread
}

// unread is the first library that is not read in full.
type unread struct {
	Link string // the page that says why; "" when all are read
	Name string // of a library of audiobooks, "" for the music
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
	albums, bare := map[string]bool{}, map[string]bool{}
	for _, h := range hints {
		byKind[h.Kind] = append(byKind[h.Kind], h)
		if h.Kind == model.HintBare {
			bare[h.Card.Folder] = true
			continue
		}
		albums[h.Card.Folder] = true
	}
	data := upkeepData{Albums: len(albums), Folders: len(bare)}
	if data.Checked, data.Files, err = s.library.Checked(); err != nil {
		s.fail(w, err)
		return
	}
	data.Findings = findings(model.HintKinds, byKind)
	if data.Unread, err = s.unread(); err != nil {
		s.fail(w, err)
		return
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
	data.Kind = kind
	data.Rows, data.More = upkeepPage(r, "/wartung", kind, rows)
	s.render(w, r, "wartung", "nav.upkeep", data)
}

// unread finds what keeps the maintenance from knowing all there is to do:
// by the state of the scans, so no folder is touched.
func (s *server) unread() (unread, error) {
	if s.library.Partial() {
		return unread{Link: "/bibliothek"}, nil
	}
	for _, name := range s.books.Names() {
		shut, err := s.books.Shut(name)
		if err != nil {
			return unread{}, err
		}
		if s.books.Partial(name) || len(shut.Told()) > 0 {
			return unread{Link: carePath(name), Name: name}, nil
		}
	}
	return unread{}, nil
}

// findings counts the hints of each kind there is, in the order of kinds.
func findings[H any](kinds []model.HintKind, byKind map[model.HintKind][]H) []finding {
	var out []finding
	for _, kind := range kinds {
		if n := len(byKind[kind]); n > 0 {
			out = append(out, finding{Kind: kind, Count: n})
		}
	}
	return out
}

// upkeepPage cuts the rows ?ab= asks for out of all, and links the next.
func upkeepPage[H any](r *http.Request, path string, kind model.HintKind, rows []H) (shown []H, more string) {
	start, _ := strconv.Atoi(r.URL.Query().Get("ab"))
	start = min(max(start, 0), len(rows))
	end := min(start+upkeepRows, len(rows))
	if end < len(rows) {
		more = path + "?art=" + string(kind) + "&ab=" + strconv.Itoa(end) + "#liste"
	}
	return rows[start:end], more
}
