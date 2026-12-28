package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
)

// upkeepRows is how many albums of one kind the maintenance page lists at once.
const upkeepRows = 200

// finding is one kind of maintenance with how many albums need it.
type finding struct {
	Kind  model.HintKind
	Count int
}

type upkeepData struct {
	Checked  int // audio files checked for damage, of Files
	Files    int
	Findings []finding
	Kind     model.HintKind // the kind listed below, or ""
	Rows     []*model.Hint
	More     string // link to the next rows, or ""
	Music    model.Gaps
	Held     []reason // see holdups
	Halts    []books.Halt
	Lanes    model.Shut // of the inbox, that nobody may look into
	CanLoud  bool       // loudness can be recomputed now
	Hidden   int        // albums taken off the list of the fakes
	Unheard  int        // and off that of the sound
	// Unfinished is the move that stopped before its last album.
	Unfinished library.Unfinished
	verdict
}

// verdict is what the start page and the maintenance go by to say that all is in order.
type verdict struct {
	Why reason // why not all is known
	troubles
}

// Fine says whether all is in order, but for what is to be tidied up.
func (v verdict) Fine() bool { return v.Why.Link == "" && !v.Any() }

// troubles are what went wrong, in the music and the books alike.
type troubles struct {
	Failing []failing
	Unmoved int      // folders of the inbox whose import failed
	Unmade  []unmade // the music first
	NotOver model.NotOver
}

// unmade are the albums or books of a library whose last change failed.
type unmade struct {
	Library string
	model.NotOver
}

// reason leads to where it says why not all is known.
type reason struct {
	Link string // "" when all is known
	Name string // of a library of audiobooks, "" for the music

	halts []books.Halt // what the service says of it, if anything
}

// failing are the waiting books of one library whose tries failed.
type failing struct {
	Library string
	books.Failing
}

// reasonsAt is where the maintenance page says what of the music is not known.
const reasonsAt = "#grund"

// upkeep shows what the albums need (L-09): one finding per kind, and the
// albums of the kind picked with ?art=.
func (s *server) upkeep(w http.ResponseWriter, r *http.Request) {
	// Asked first: a scan that ends meanwhile must not vouch for older findings.
	music, err := s.library.Gaps()
	if err != nil {
		s.fail(w, err)
		return
	}
	hints, err := s.library.Hints()
	if err != nil {
		s.fail(w, err)
		return
	}

	// By address: a hint is large, and there are thousands.
	byKind := map[model.HintKind][]*model.Hint{}
	for i := range hints {
		byKind[hints[i].Kind] = append(byKind[hints[i].Kind], &hints[i])
	}
	data := upkeepData{Music: music, CanLoud: s.library.CanLoud()}
	if data.Checked, data.Files, err = s.library.Checked(); err != nil {
		s.fail(w, err)
		return
	}
	data.Findings = findings(model.HintKinds, byKind)
	if data.verdict, err = s.verdict(data.Music); err != nil {
		s.fail(w, err)
		return
	}
	if data.Held, err = s.holdups(); err != nil {
		s.fail(w, err)
		return
	}
	data.Halts, data.Lanes = haltsOf(data.Held, ""), s.inbox.Shut()
	if data.Unfinished, err = s.library.Unfinished(); err != nil {
		s.fail(w, err)
		return
	}

	kind := picked(r, data.Findings)
	// Told at their finding; with all of them hidden there is none, and the
	// way back must stay.
	if kind == model.HintFake || len(byKind[model.HintFake]) == 0 {
		if data.Hidden, err = s.library.HiddenFakes(); err != nil {
			s.fail(w, err)
			return
		}
	}
	if kind == model.HintSound || len(byKind[model.HintSound]) == 0 {
		if data.Unheard, err = s.library.HiddenHeard(); err != nil {
			s.fail(w, err)
			return
		}
	}
	rows := byKind[kind]
	if len(rows) == 0 {
		s.render(w, r, "wartung", "nav.upkeep", data)
		return
	}
	// By folder; the copies of one release stand together.
	slices.SortFunc(rows, func(a, b *model.Hint) int {
		if kind == model.HintTwin || kind == model.HintClash {
			return cmp.Or(strings.Compare(a.Card.ReleaseID, b.Card.ReleaseID), strings.Compare(a.Card.Folder, b.Card.Folder))
		}
		return strings.Compare(a.Card.Folder, b.Card.Folder)
	})
	data.Kind = kind
	data.Rows, data.More = upkeepPage(r, "/wartung", kind, rows)
	s.render(w, r, "wartung", "nav.upkeep", data)
}

// holdups lead to what keeps Kontor from going on by itself, the music first.
// What that is, the services say that do the work. The maintenance of each side
// tells of all.
func (s *server) holdups() (out []reason, err error) {
	shut, err := s.shutIn("")
	if err != nil {
		return nil, err
	}
	music, err := s.musicHalts()
	if err != nil {
		return nil, err
	}
	// No import of music asks for the last scan, but after a failed one nothing
	// is calm: the folder may be away.
	scan := s.library.Progress()
	if len(shut.Told()) > 0 || len(s.inbox.Shut()) > 0 || len(music) > 0 || !scan.Running && scan.Err != "" {
		out = append(out, reason{Link: "/wartung" + reasonsAt, halts: music})
	}

	for _, name := range s.books.Names() {
		halts, err := s.books.Halts(name)
		if err != nil {
			return nil, err
		}
		if len(halts) > 0 {
			out = append(out, reason{Link: carePath(name) + reasonsAt, Name: name, halts: halts})
		}
	}
	return out, nil
}

// verdict looks at all libraries. Gaps are those of the music: they were asked first.
func (s *server) verdict(music model.Gaps) (out verdict, err error) {
	if out.Why, err = s.why(music); err != nil {
		return out, err
	}
	out.troubles, err = s.troubles()
	return out, err
}

func (s *server) troubles() (out troubles, err error) {
	if out.Failing, err = s.failing(); err != nil {
		return out, err
	}
	if out.Unmoved, err = s.inbox.Failing(); err != nil {
		return out, err
	}
	failed, err := s.history.Failed()
	if err != nil {
		return out, err
	}
	for _, name := range append([]string{model.MusicLibrary}, s.books.Names()...) {
		if found, ok := failed[name]; ok {
			out.Unmade = append(out.Unmade, unmade{name, found})
		}
	}
	out.NotOver, err = s.history.NotOver()
	return out, err
}

// Any says whether anything went wrong.
func (t troubles) Any() bool {
	return len(t.Failing) > 0 || t.Unmoved > 0 || len(t.Unmade) > 0 || t.NotOver.Count > 0
}

// Troubles is for the head both pages share.
func (t troubles) Troubles() troubles { return t }

// failing are the libraries with waiting books that do not work now.
func (s *server) failing() (out []failing, err error) {
	for _, name := range s.books.Names() {
		found, err := s.books.Failing(name)
		if err != nil {
			return nil, err
		}
		if found.Count > 0 {
			out = append(out, failing{name, found})
		}
	}
	return out, nil
}

// haltsOf are the halts of the music or a library among what holdups found.
func haltsOf(held []reason, name string) []books.Halt {
	for _, one := range held {
		if one.Name == name {
			return one.halts
		}
	}
	return nil
}

// musicHalts is what holds up the music, the folders of library and inbox nobody may
// look into aside: those have their own words.
func (s *server) musicHalts() ([]books.Halt, error) {
	block, why, err := s.inbox.Halt()
	if err != nil || block == "" || block == inbox.BlockShut || block == inbox.BlockLane {
		return nil, err
	}
	return []books.Halt{{Flaw: why}}, nil
}

// toTell are the halts the care page of a library names nowhere else: its folders
// nobody may look into and its unclear books stand above already.
func toTell(halts []books.Halt) []books.Halt {
	told := []model.BookHeld{model.HeldLibrary, model.HeldCare, model.HeldName, model.HeldAuthor}
	return slices.DeleteFunc(halts, func(h books.Halt) bool { return slices.Contains(told, h.Why) })
}

// picked is the finding ?art= asks for, or else the first: the page always
// lists one.
func picked(r *http.Request, found []finding) model.HintKind {
	kind := model.HintKind(r.URL.Query().Get("art"))
	if len(found) == 0 || slices.ContainsFunc(found, func(f finding) bool { return f.Kind == kind }) {
		return kind
	}
	return found[0].Kind
}

// why finds the first library that is not known in full, the music first.
func (s *server) why(music model.Gaps) (reason, error) {
	if !music.Known() {
		return reason{Link: reasonsAt}, nil
	}
	for _, name := range s.books.Names() {
		gaps, err := s.care.Gaps(name)
		if err != nil {
			return reason{}, err
		}
		if !gaps.Known() {
			return reason{Link: carePath(name), Name: name}, nil
		}
	}
	return reason{}, nil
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
