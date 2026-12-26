package library

import (
	"cmp"
	"errors"
	"log/slog"
	"path"
	"reflect"
	"slices"
	"time"

	"kontor/internal/model"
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
	Clashes int // of Moves: the folder is another album's, several want it, or nobody can look into it
	NoPath  int // albums whose tags give no path, also where it is so today
	Moves   []Move
	Example Example // an album that moves, of Moves if one can, else one that stays
}

// Move is an album the other rules want elsewhere than today's do.
type Move struct {
	Folder string // where it is
	Title  string // of the album
	Now    string // where today's rules want it; "" without a path
	New    string // where the others want it; "" without a path
	File   string // the name of its first file then
	Clash  bool
}

// ErrOutdated means kontor.yaml got other rules while the owner tried some.
var ErrOutdated = settings.ErrOutdated

// ErrNoSave means the rules in kontor.yaml cannot be changed from here.
var ErrNoSave = model.Unavailable("the rules in kontor.yaml cannot be changed from here")

// RuleText is what the owner starts from when changing the path rules.
type RuleText struct {
	Text  string
	Stamp string // for SaveRules; "" when they cannot be saved
	// Waits says that kontor.yaml has other rules than those in use: Kontor
	// reads them when it starts.
	Waits bool
	// Unread says that the rules in kontor.yaml could not be read, so these
	// are those in use.
	Unread bool
}

// UseConfig lets the owner save rules in the kontor.yaml of this folder. Call
// it before use.
func (s *Service) UseConfig(dir string) { s.config = dir }

// RulesText returns the path rules of kontor.yaml, or those in use when its
// part cannot be read.
func (s *Service) RulesText() (RuleText, error) {
	used := s.rules.Settings()
	text, err := used.Text()
	if err != nil || s.config == "" {
		return RuleText{Text: text}, err
	}
	section, err := settings.ReadSection(s.config)
	if err != nil {
		slog.Warn("the path rules cannot be saved", "err", err)
		return RuleText{Text: text, Unread: true}, nil
	}
	return RuleText{Text: cmp.Or(section.Text, text), Stamp: section.Stamp, Waits: !reflect.DeepEqual(section.Paths, used)}, nil
}

// SaveRules writes rules that work into kontor.yaml, for the next start; its
// other settings and the version before stay. No album moves.
func (s *Service) SaveRules(text, stamp string) error {
	if s.config == "" || stamp == "" {
		return ErrNoSave
	}
	if _, err := s.Try(text); err != nil {
		return err
	}
	err := settings.SaveSection(s.config, text, stamp, time.Now())
	if errors.Is(err, settings.ErrSection) {
		return errors.Join(ErrRules, err)
	}
	return err
}

// Try tells what the rules in text would do.
func (s *Service) Try(text string) (Trial, error) {
	rules, err := rulesOf(text)
	if err != nil {
		return Trial{}, err
	}
	firsts, among, err := s.firstTracks()
	if err != nil {
		return Trial{}, err
	}
	folders, err := s.albums.Folders()
	if err != nil {
		return Trial{}, err
	}

	slices.SortFunc(firsts, func(a, b first) int { return cmp.Compare(a.folder, b.folder) })

	users := usersOf(folders)
	out := Trial{Albums: len(firsts)}
	thens := make([]spot, len(firsts))
	for i, f := range firsts {
		now, err := place(s.rules, f, among)
		if err != nil {
			return Trial{}, err
		}
		then, err := place(rules, f, among)
		if err != nil {
			return Trial{}, errors.Join(ErrRules, err)
		}
		thens[i] = then
		users.want(f.folder, then.dir)
		out.count(f, now, then)
	}

	shut, err := s.albums.Shut()
	if err != nil {
		return Trial{}, err
	}
	hidden := shut.Set()
	for i, m := range out.Moves {
		if users.clash(m.Folder, m.New) || m.New != "" && hidden.Touches(m.New) {
			out.Moves[i].Clash = true
			out.Clashes++
		}
	}
	return out, s.name(&out, pick(firsts, thens, out.Moves, users, hidden))
}

// name adds what the albums of a trial and its example are called, and the
// colour of the example's cover.
func (s *Service) name(out *Trial, example Example) error {
	names := map[string]Example{}
	err := s.albums.Names(func(folder, artist, title string) {
		names[folder] = Example{Artist: artist, Title: title}
	})
	if err != nil {
		return err
	}
	for i, m := range out.Moves {
		out.Moves[i].Title = names[m.Folder].Title
	}

	if example.Folder == "" {
		return nil
	}
	colors, err := s.albums.Colors([]string{example.Folder})
	example.Artist, example.Title, example.Color = names[example.Folder].Artist, names[example.Folder].Title, colors[example.Folder]
	out.Example = example
	return err
}

// rulesOf reads path rules; ErrRules when they cannot be used.
func rulesOf(text string) (*paths.Rules, error) {
	set, err := settings.ReadPaths(text)
	if err != nil {
		return nil, errors.Join(ErrRules, err)
	}
	rules, err := paths.New(set)
	if err != nil {
		return nil, errors.Join(ErrRules, err)
	}
	return rules, nil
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

// place works out where rules want an album, told by its first track. An
// album in that very folder, however its letters are written, stays in it.
func place(rules *paths.Rules, f first, among *paths.Catalogue) (spot, error) {
	track, err := rules.TrackAmong(f.tags, path.Ext(f.name), among, f.folder)
	if errors.Is(err, paths.ErrTags) {
		return spot{}, nil
	}
	dir := path.Dir(track)
	if model.SameFolder(dir, f.folder) {
		dir = f.folder
	}
	return spot{dir: dir, file: path.Base(track)}, err
}

// users counts for a folder the album in it, read or not, and those that want
// it from elsewhere.
type users map[string]int

func usersOf(folders []string) users {
	out := users{}
	for _, folder := range folders {
		out[model.FolderForm(folder)]++
	}
	return out
}

// want takes in that the album in from is wanted in to; "" is no folder.
func (u users) want(from, to string) {
	if to != "" && to != from {
		u[model.FolderForm(to)]++
	}
}

// clash says whether the album in from cannot go to to: another one is there,
// or wants to go there too.
func (u users) clash(from, to string) bool {
	return to != "" && to != from && u[model.FolderForm(to)] > 1
}
