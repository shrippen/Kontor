package library

import (
	"cmp"
	"errors"
	"log/slog"
	"path"
	"reflect"
	"slices"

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
	Shown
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
	Stamp string // for StageRules; "" when they cannot be staged
	// Waits says that kontor.yaml has other rules than those in use: Kontor
	// reads them when it starts.
	Waits bool
	// Unread says that the rules in kontor.yaml could not be read, so these
	// are those in use.
	Unread bool
}

// RuleStore keeps the sections of rules, as services/setup does in the draft of
// the settings. They take effect once that is saved.
type RuleStore interface {
	Section(key string) (settings.Section, error)
	StageSection(key, text, stamp string) error
}

// UseConfig lets the owner stage rules. Call it before use.
func (s *Service) UseConfig(store RuleStore) { s.config = store }

// RulesText returns the path rules of kontor.yaml, or those in use when its
// part cannot be read.
func (s *Service) RulesText() (RuleText, error) {
	used := s.rules.Settings()
	return s.ruleText(ruleSection{
		used:   used.Text,
		key:    settings.PathsKey,
		waits:  func(section settings.Section) bool { return !reflect.DeepEqual(section.Paths, used) },
		unread: "the path rules cannot be saved",
	})
}

// ruleSection tells how one section of rules in kontor.yaml is shown.
type ruleSection struct {
	used   func() (string, error)      // the rules in use
	key    string                      // of the section
	waits  func(settings.Section) bool // the file has other rules than those in use
	unread string                      // logged when the section cannot be read
}

// ruleText returns a section of kontor.yaml, or the rules in use when it
// cannot be read or has none.
func (s *Service) ruleText(of ruleSection) (RuleText, error) {
	text, err := of.used()
	if err != nil || s.config == nil {
		return RuleText{Text: text}, err
	}
	section, err := s.config.Section(of.key)
	if err != nil {
		slog.Warn(of.unread, "err", err)
		return RuleText{Text: text, Unread: true}, nil
	}
	return RuleText{Text: cmp.Or(section.Text, text), Stamp: section.Stamp, Waits: of.waits(section)}, nil
}

// StageRules stages rules that work; they take effect with the next start. No
// album moves.
func (s *Service) StageRules(text, stamp string) error {
	check := func() error {
		_, err := s.Try(text)
		return err
	}
	return s.stageSection(settings.PathsKey, check, text, stamp)
}

// stageSection puts text into the section of key, if check finds that its rules
// work.
func (s *Service) stageSection(key string, check func() error, text, stamp string) error {
	if s.config == nil || stamp == "" {
		return ErrNoSave
	}
	if err := check(); err != nil {
		return err
	}
	err := s.config.StageSection(key, text, stamp)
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

	added, err := s.albums.Added()
	if err != nil {
		return Trial{}, err
	}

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
	out.Counted, out.Idle = len(firsts), idle(rules, thens)
	out.Examples, err = examples(rules, firsts, thens, among, added, users, hidden)
	if err != nil {
		return Trial{}, errors.Join(ErrRules, err)
	}
	return out, s.name(&out)
}

// name adds what the albums of a trial and its examples are called, and the
// colour of the examples' covers.
func (s *Service) name(out *Trial) error {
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

	var folders []string
	for _, e := range out.Examples {
		if e.Folder != "" {
			folders = append(folders, e.Folder)
		}
	}
	colors, err := s.albums.Colors(folders)
	for i, e := range out.Examples {
		if e.Folder != "" {
			out.Examples[i].Artist, out.Examples[i].Title, out.Examples[i].Color = names[e.Folder].Artist, names[e.Folder].Title, colors[e.Folder]
		}
	}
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

// spot is where rules want a track; without dir and file when its tags give no path.
type spot struct {
	dir, file string
	rule      int // that did it, see paths.Rules.TrackBy
}

// place works out where rules want an album, told by its first track. An
// album in that very folder, however its letters are written, stays in it.
func place(rules *paths.Rules, f first, among *paths.Catalogue) (spot, error) {
	track, rule, err := rules.TrackBy(f.tags, path.Ext(f.name), among, f.folder)
	if errors.Is(err, paths.ErrTags) {
		return spot{rule: rule}, nil
	}
	dir := path.Dir(track)
	if model.SameFolder(dir, f.folder) {
		dir = f.folder
	}
	return spot{dir: dir, file: path.Base(track), rule: rule}, err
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
