package albumcare

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
)

// The preview of a move (S-03): each album on its own (move.go), then what
// holds only for all together: two albums for one folder, a folder in another
// spelling, and who is the last to leave an artist's folder.

// AskMove queues the preview of moving these albums by the path rules.
func (s *Service) AskMove(folders []string) error {
	if len(folders) == 0 {
		return ErrNonePicked
	}
	return s.askMoves(func() ([]string, error) { return folders, nil })
}

// AskMovePicked is AskMove for the picked albums.
func (s *Service) AskMovePicked() error {
	folders, err := s.albums.Picked()
	if err != nil {
		return err
	}
	return s.AskMove(folders)
}

// AskMoveKind is AskMove for the albums the maintenance lists under a kind of
// folder that differs.
func (s *Service) AskMoveKind(kind model.HintKind) error {
	hints, err := s.lib.Hints()
	if err != nil {
		return err
	}
	var folders []string
	for _, h := range hints {
		if h.Kind == kind {
			folders = append(folders, h.Card.Folder)
		}
	}
	return s.AskMove(folders)
}

// AskMoveAll is AskMove for every album but those that did not follow a
// special rule, perhaps on purpose.
func (s *Service) AskMoveAll() error {
	return s.askMoves(func() ([]string, error) {
		s.lib.Settle() // the special rule holds for the files as they are
		folders, err := s.albums.Folders()
		if err != nil {
			return nil, err
		}
		wanted, err := s.albums.Wanted()
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(folders, func(f string) bool { return wanted[f].Rule != "" }), nil
	})
}

func (s *Service) askMoves(pick func() ([]string, error)) error {
	return s.ask(ForMove, func(ctx context.Context) (Many, error) {
		folders, err := pick()
		if err != nil {
			return Many{}, err
		}
		return s.planMoves(ctx, folders)
	})
}

// planMoves is the preview of moving the albums in these folders.
func (s *Service) planMoves(ctx context.Context, folders []string) (Many, error) {
	m, err := s.newMover()
	if err != nil {
		return Many{}, err
	}
	roots := make([]string, len(folders))
	for i, f := range folders {
		roots[i] = m.rootOf(f)
	}
	slices.Sort(roots)

	var out Many
	for _, root := range slices.Compact(roots) {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		move, err := m.moveOf(ctx, root)
		left, skipped := errors.AsType[*leftOut](err)
		switch {
		case errors.Is(err, errInPlace):
			out.Unchanged++
		case skipped:
			out.Skipped = append(out.Skipped, left.skip(root))
		case err != nil:
			return out, err
		default:
			out.Moves = append(out.Moves, move)
		}
	}

	out.shared()
	m.spelled(&out)
	out.splits = !m.sampleStands(out.Moves)
	return out, m.pictured(&out)
}

func (l *leftOut) skip(folder string) Skip {
	return Skip{Folder: folder, Why: l.why, Other: l.other, Err: l.err}
}

// leave takes the albums out of the preview that why names, by their folder
// and what is in the way.
func (m *Many) leave(why SkipWhy, in map[string]string) {
	m.Moves = slices.DeleteFunc(m.Moves, func(move AlbumMove) bool {
		other, out := in[move.Folder]
		if out {
			m.Skipped = append(m.Skipped, Skip{Folder: move.Folder, Why: why, Other: other})
		}
		return out
	})
}

// shared leaves out the albums that want one folder, however its letters are
// written: %aunique could not tell them apart.
func (m *Many) shared() {
	wants := map[string][]string{}
	for _, move := range m.Moves {
		key := model.AnyCaseForm(move.To)
		wants[key] = append(wants[key], move.Folder)
	}
	out := map[string]string{}
	for _, folders := range wants {
		if len(folders) < 2 {
			continue
		}
		for i, f := range folders {
			out[f] = folders[(i+1)%len(folders)]
		}
	}
	m.leave(skipShared, out)
}

// spellings are the folders there will be, by their form without case:
// "ann" → "Ann", "ann".
type spellings map[string]map[string]bool

func (s spellings) add(folder string) {
	for ; folder != "." && folder != "/"; folder = path.Dir(folder) {
		key := model.AnyCaseForm(folder)
		if s[key] == nil {
			s[key] = map[string]bool{}
		}
		s[key][folder] = true
	}
}

// other is a folder on the way to this one that is written otherwise, or "".
func (s spellings) other(folder string) string {
	for ; folder != "." && folder != "/"; folder = path.Dir(folder) {
		for written := range s[model.AnyCaseForm(folder)] {
			if written != folder {
				return written
			}
		}
	}
	return ""
}

// spelled leaves out the albums that would make a folder beside one that
// differs only in case or form: a disk may take both for one. An album left
// out stays, which may hold back another one.
func (m *mover) spelled(plan *Many) {
	for {
		moving := map[string]bool{}
		there := spellings{}
		for _, move := range plan.Moves {
			for _, f := range move.folders {
				moving[f] = true
			}
			there.add(move.To)
		}
		for _, f := range m.folders {
			if !moving[f] {
				there.add(f)
			}
		}

		out := map[string]string{}
		for _, move := range plan.Moves {
			if other := there.other(move.To); move.To != move.Folder && other != "" {
				out[move.Folder] = other
			}
		}
		if len(out) == 0 {
			return
		}
		plan.leave(skipSpelling, out)
	}
}

// pictured notes on the albums what becomes of the pictures of their artist:
// they go with the last one that leaves his folder. A folder gets those of one
// only, the first to come.
func (m *mover) pictured(plan *Many) error {
	moving := map[string]bool{}
	for _, move := range plan.Moves {
		for _, f := range move.folders {
			moving[f] = true
		}
	}

	last := map[string]int{} // the artist's folder → the last album of the preview from it
	for i, move := range plan.Moves {
		if up := path.Dir(move.Folder); up != "." && up != path.Dir(move.To) {
			last[up] = i
		}
	}
	given := map[string]bool{} // artist folders that get pictures
	for _, up := range slices.SortedFunc(maps.Keys(last), func(a, b string) int { return cmp.Compare(last[a], last[b]) }) {
		i := last[up]
		into := model.AnyCaseForm(path.Dir(plan.Moves[i].To))
		names, err := m.pictures(up)
		if err != nil || len(names) == 0 {
			continue // what cannot be looked at stays, and the run tells
		}
		take, err := m.takesPictures(plan.Moves[i])
		if err != nil {
			return err
		}
		stays := slices.ContainsFunc(m.below(up), func(f string) bool {
			return !moving[f] || strings.HasPrefix(f, up+"/") && m.staysUnder(plan, f, up)
		})
		if take && !stays && !given[into] {
			plan.Moves[i].Picture, given[into] = names, true
			continue
		}
		plan.Moves[i].Stays = names
	}
	return nil
}

// staysUnder says whether the album that was in f lies below up after the
// move.
func (m *mover) staysUnder(plan *Many, f, up string) bool {
	return slices.ContainsFunc(plan.Moves, func(move AlbumMove) bool {
		return slices.Contains(move.folders, f) && strings.HasPrefix(move.To+"/", up+"/")
	})
}
