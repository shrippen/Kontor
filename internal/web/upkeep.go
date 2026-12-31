package web

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	healthsrv "kontor/internal/services/health"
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
	Listed   cut                 // which of them these are
	Acts     map[string]*careAct // of the rows, by folder
	Music    model.Gaps
	Held     []reason // see holdups
	Halts    []model.Halt
	Lanes    model.Shut // of the inbox, that nobody may look into
	CanLoud  bool       // loudness can be recomputed now
	CanMove  bool       // albums can be moved now
	CanTwice bool       // albums that are there twice can be compared now
	Hidden   int        // albums taken off the list of the fakes
	Unheard  int        // and off that of the sound
	// Unfinished is the move that stopped before its last album.
	Unfinished albumcare.Unfinished
	verdict
}

// verdict is what the start page and the maintenance go by to say that all is in order.
type verdict struct {
	healthsrv.Verdict
	Why reason // why not all is known
}

// reason leads to where it says why not all is known.
type reason struct {
	Link string // "" when all is known
	Name string // of a library of audiobooks, "" for the music

	halts []model.Halt // what the service says of it, if anything
}

// reasonsAt is where the maintenance page says what of the music is not known.
const reasonsAt = "#grund"

// upkeep shows what the albums need (L-09): one finding per kind, and the
// albums of the kind picked with ?art=.
func (s *server) upkeep(w http.ResponseWriter, r *http.Request) {
	// Asked first: a scan that ends meanwhile must not vouch for older findings.
	music, err := s.Library.Gaps()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hints, err := s.Library.Hints()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// By address: a hint is large, and there are thousands.
	byKind := map[model.HintKind][]*model.Hint{}
	for i := range hints {
		byKind[hints[i].Kind] = append(byKind[hints[i].Kind], &hints[i])
	}
	data := upkeepData{Music: music, CanLoud: s.AlbumCare.CanLoud(), CanMove: s.AlbumCare.CanRun(), CanTwice: s.AlbumCare.CanBack()}
	if data.Checked, data.Files, err = s.Library.Checked(); err != nil {
		s.fail(w, r, err)
		return
	}
	data.Findings = findings(model.HintKinds, byKind)
	if data.verdict, err = s.verdict(data.Music); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Held, err = s.holdups(); err != nil {
		s.fail(w, r, err)
		return
	}
	data.Halts, data.Lanes = haltsOf(data.Held, ""), s.Inbox.Shut()
	if data.Unfinished, err = s.AlbumCare.Unfinished(); err != nil {
		s.fail(w, r, err)
		return
	}

	kind := picked(r, data.Findings)
	if err = s.countHidden(&data, kind, byKind); err != nil {
		s.fail(w, r, err)
		return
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
	data.Rows, data.Listed = upkeepPage(r, "/wartung", kind, rows)
	if data.Acts, err = s.actsOf(kind, data.Rows); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "wartung", "nav.upkeep", data)
}

// countHidden tells what was taken off the lists. It is told at the finding;
// with all of them hidden there is none, and the way back must stay.
func (s *server) countHidden(data *upkeepData, kind model.HintKind, byKind map[model.HintKind][]*model.Hint) (err error) {
	if kind == model.HintFake || len(byKind[model.HintFake]) == 0 {
		if data.Hidden, err = s.Library.HiddenFakes(); err != nil {
			return err
		}
	}
	if kind == model.HintSound || len(byKind[model.HintSound]) == 0 {
		data.Unheard, err = s.Library.HiddenHeard()
	}
	return err
}

// reasonsOf is where the maintenance of the music or a library says why.
func reasonsOf(library string) string {
	if library == model.MusicLibrary {
		return "/wartung" + reasonsAt
	}
	return carePath(library) + reasonsAt
}

// holdups lead to what keeps Kontor from going on by itself, the music first.
// The maintenance of each side tells of all.
func (s *server) holdups() (out []reason, err error) {
	held, err := s.Health.Holdups()
	for _, one := range held {
		out = append(out, reason{Link: reasonsOf(one.Library), Name: one.Library, halts: one.Halts})
	}
	return out, err
}

// verdict asks the service on health. Gaps are those of the music: they were asked first.
func (s *server) verdict(music model.Gaps) (verdict, error) {
	found, err := s.Health.Verdict(music)
	out := verdict{Verdict: found}
	switch {
	case !found.Unread:
	case found.Library == model.MusicLibrary:
		out.Why = reason{Link: reasonsAt}
	default:
		out.Why = reason{Link: carePath(found.Library), Name: found.Library}
	}
	return out, err
}

// haltsOf are the halts of the music or a library among what holdups found.
func haltsOf(held []reason, name string) []model.Halt {
	for _, one := range held {
		if one.Name == name {
			return one.halts
		}
	}
	return nil
}

// toTell are the halts the care page of a library names nowhere else: its folders
// nobody may look into and its unclear books stand above already.
func toTell(halts []model.Halt) []model.Halt {
	told := []model.BookHeld{model.HeldLibrary, model.HeldCare, model.HeldName, model.HeldAuthor}
	return slices.DeleteFunc(halts, func(h model.Halt) bool { return slices.Contains(told, h.Why) })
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

// upkeepPage cuts the rows ?ab= asks for out of all, of a finding's list.
func upkeepPage[H any](r *http.Request, path string, kind model.HintKind, rows []H) ([]H, cut) {
	at := rowAddress(r.URL.Query(), path+"?art="+string(kind)+"&", "#liste")
	return cutList(rows, upkeepRows, at)
}
