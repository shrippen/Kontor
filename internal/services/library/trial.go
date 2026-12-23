package library

import (
	"cmp"
	"errors"
	"path"
	"slices"

	"kontor/internal/paths"
	"kontor/internal/settings"
)

// ErrRules means the text holds no rules that could be used.
var ErrRules = errors.New("these rules do not work")

// Trial is what other path rules would do to the library (S-02). It is
// computed from the catalogue; nothing is stored or moved.
type Trial struct {
	Albums  int // with a readable track
	OffNow  int // whose folder is not where today's rules want it
	Off     int // the same with the other rules
	Renamed int // whose files get other names, told by the first; the folder stays
	Clashes int // of Moves: the folder is another album's, or several want it
	NoPath  int // albums whose tags give no path, also where it is so today
	Moves   []Move
}

// Move is an album the other rules want elsewhere than today's do.
type Move struct {
	Folder string // where it is
	Now    string // where today's rules want it; "" without a path
	New    string // where the others want it; "" without a path
	File   string // the name of its first file then
	Clash  bool
}

// RulesText returns the path rules in use, as kontor.yaml has them.
func (s *Service) RulesText() (string, error) { return s.rules.Settings().Text() }

// Try tells what the rules in text would do.
func (s *Service) Try(text string) (Trial, error) {
	set, err := settings.ReadPaths(text)
	if err != nil {
		return Trial{}, errors.Join(ErrRules, err)
	}
	rules, err := paths.New(set)
	if err != nil {
		return Trial{}, errors.Join(ErrRules, err)
	}
	firsts, among, err := s.firstTracks()
	if err != nil {
		return Trial{}, err
	}
	folders, err := s.albums.Folders()
	if err != nil {
		return Trial{}, err
	}

	users := map[string]int{} // of a folder: the album in it, and those that want it from elsewhere
	for _, folder := range folders {
		users[folder]++
	}
	out := Trial{Albums: len(firsts)}
	for _, f := range firsts {
		now, err := place(s.rules, f, among)
		if err != nil {
			return Trial{}, err
		}
		then, err := place(rules, f, among)
		if err != nil {
			return Trial{}, errors.Join(ErrRules, err)
		}
		if then.dir != "" && then.dir != f.folder {
			users[then.dir]++
		}
		out.count(f, now, then)
	}

	for i, m := range out.Moves {
		if m.New != "" && m.New != m.Folder && users[m.New] > 1 {
			out.Moves[i].Clash = true
			out.Clashes++
		}
	}
	slices.SortFunc(out.Moves, func(a, b Move) int { return cmp.Compare(a.Folder, b.Folder) })
	return out, nil
}

// count takes in one album.
func (t *Trial) count(f first, now, then spot) {
	if now.dir != f.folder {
		t.OffNow++
	}
	if then.dir != f.folder {
		t.Off++
	}
	if then.dir == "" {
		t.NoPath++
	}
	if now.dir != then.dir {
		t.Moves = append(t.Moves, Move{Folder: f.folder, Now: now.dir, New: then.dir, File: then.file})
		return
	}
	if now.file != then.file {
		t.Renamed++
	}
}

// spot is where rules want a track; empty when its tags give no path.
type spot struct{ dir, file string }

func place(rules *paths.Rules, f first, among *paths.Catalogue) (spot, error) {
	track, err := rules.TrackAmong(f.tags, path.Ext(f.name), among, f.folder)
	if errors.Is(err, paths.ErrTags) {
		return spot{}, nil
	}
	return spot{dir: path.Dir(track), file: path.Base(track)}, err
}
