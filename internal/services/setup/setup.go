// Package setup changes the settings of Kontor from its pages: kontor.yaml and
// the keys of other services. Changes are gathered first and saved together, as
// they take effect with a restart:
//
//	form ─► Stage ─► draft (in memory) ─► Changes ─► Save ─┬─► kontor.yaml
//	                                                       ├─► kontor.db (sealed)
//	                                                       └─► restart
package setup

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/crypto"
	"kontor/internal/model"
	"kontor/internal/settings"
)

var (
	// ErrOutdated means the draft or kontor.yaml is another than what the owner
	// saw.
	ErrOutdated = settings.ErrOutdated
	// ErrRefused means Kontor could not work with these settings; what it says
	// is wrong comes with it.
	ErrRefused = errors.New("these settings do not work")
	// ErrBroken means kontor.yaml does not work by itself, whatever the draft.
	ErrBroken = model.Unavailable("kontor.yaml does not work as it stands")
	// ErrUnread means the section to change cannot be found in kontor.yaml as it
	// stands: no text put there is to blame.
	ErrUnread = errors.New("the section cannot be read")
	// ErrNoKey means keys cannot be stored.
	ErrNoKey = crypto.ErrNoKey
	// ErrNoLibrary means there is no library of this number.
	ErrNoLibrary = model.NotFound("there is no such library")
)

// Store keeps sealed keys by their names.
type Store interface {
	All() (map[string][]byte, error)
	Put(map[string][]byte) error
}

// Parts are what the service works with.
type Parts struct {
	Dir   string // the folder of kontor.yaml
	Store Store
	Keys  *Ring
	// Works says whether Kontor could start with these settings, beyond what
	// package settings checks.
	Works func(settings.Settings) error
	// Restart starts Kontor anew once nothing writes.
	Restart func()
}

// Service holds the draft.
type Service struct {
	dir     string
	store   Store
	keyring *Ring
	works   func(settings.Settings) error
	restart func()
	now     func() time.Time

	mu    sync.Mutex
	parts settings.Parts    // the changed sections
	bases map[string]string // what they were in the file
	keys  map[string]string // the changed keys; "": removed
	stamp int               // of the draft: another after each change

	count atomic.Int64 // sections and keys changed; read without mu
}

// New returns the service.
func New(p Parts) *Service {
	return &Service{dir: p.Dir, store: p.Store, keyring: p.Keys, works: p.Works, restart: p.Restart, now: time.Now,
		parts: settings.Parts{}, bases: map[string]string{}, keys: map[string]string{}}
}

// changed notes that the draft is another; s.mu is held.
func (s *Service) changed() {
	s.stamp++
	s.count.Store(int64(len(s.parts) + len(s.keys)))
}

// file is kontor.yaml as it stands.
func (s *Service) file() ([]byte, error) { return os.ReadFile(filepath.Join(s.dir, settings.FileName)) }

// draft is the text with the changes, and the settings it makes; s.mu is held.
func (s *Service) draft(parts settings.Parts) ([]byte, settings.Settings, error) {
	data, err := s.file()
	if err != nil {
		return nil, settings.Settings{}, err
	}
	fresh, err := settings.Patch(data, parts)
	if err != nil {
		return nil, settings.Settings{}, errors.Join(ErrRefused, err)
	}
	set, err := settings.Check(s.dir, fresh)
	if err != nil {
		return nil, set, errors.Join(ErrRefused, err)
	}
	if s.works != nil {
		if err := s.works(set); err != nil {
			return nil, set, errors.Join(ErrRefused, err)
		}
	}
	return fresh, set, nil
}

// Settings are those of kontor.yaml with the draft.
func (s *Service) Settings() (settings.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, set, err := s.draft(s.parts)
	return set, err
}

// Fitted is Settings, but drops a draft that no longer fits kontor.yaml, as that
// was changed by hand. While the file itself is at fault (ErrBroken), the draft
// waits.
func (s *Service) Fitted() (set settings.Settings, dropped bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, set, err = s.draft(s.parts)
	if !errors.Is(err, ErrRefused) {
		return set, false, err
	}
	_, set, err = s.draft(nil)
	if errors.Is(err, ErrRefused) {
		return set, false, fmt.Errorf("%w: %w", ErrBroken, err)
	}
	if err != nil {
		return set, false, err
	}
	s.clear()
	return set, true, nil
}

// Stage takes the values of fields, by their paths, into the draft. None is
// taken if Kontor could not work with all. shown is what the page showed: a
// field sent as it was shown is no wish to change it, as the draft may be
// another since. ErrOutdated if a library has another number now.
func (s *Service) Stage(fields []settings.Field, values, shown map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, set, err := s.draft(s.parts)
	if err != nil {
		return err
	}
	values = maps.Clone(values)
	settings.Whole(values)
	for path, was := range shown {
		if settings.NamesLibrary(path) && set.Value(path) != was {
			return ErrOutdated
		}
	}
	return s.change(func(edit func(path []string, value *yaml.Node) error) error {
		for _, field := range fields {
			value, sent := values[field.Path]
			if was, known := shown[field.Path]; known && strings.TrimSpace(value) == was {
				continue
			}
			if !sent || strings.TrimSpace(value) == set.Value(field.Path) {
				continue
			}
			if err := edit(strings.Split(field.Path, "."), field.Node(value)); err != nil {
				return err
			}
		}
		return nil
	})
}

// change lets edit alter a copy of the draft and keeps that if it works; s.mu
// is held.
func (s *Service) change(edit func(func(path []string, value *yaml.Node) error) error) error {
	data, err := s.file()
	if err != nil {
		return err
	}
	parts := maps.Clone(s.parts)
	err = edit(func(path []string, value *yaml.Node) error {
		key := path[0]
		section, changed := parts[key]
		if !changed {
			section = settings.RawSection(data, key)
		}
		text, err := settings.Put(section, path, value)
		if err != nil {
			return err
		}
		parts[key] = text
		return nil
	})
	if err != nil {
		return errors.Join(ErrRefused, err)
	}
	return s.keep(data, parts)
}

// keep makes parts the draft if Kontor could work with them. A section that is
// as in the file is no change.
func (s *Service) keep(data []byte, parts settings.Parts) error {
	_, now, err := s.draft(parts)
	if err != nil {
		return err
	}
	was, err := settings.Check(s.dir, data)
	if err != nil {
		return errors.Join(ErrRefused, err)
	}

	bases := map[string]string{}
	for key := range parts {
		if same(was, now, key) {
			delete(parts, key)
			continue
		}
		base, known := s.bases[key]
		if !known {
			base = settings.RawSection(data, key)
		}
		bases[key] = base
	}
	s.parts, s.bases = parts, bases
	s.changed()
	return nil
}

// same says whether both hold the same under a key. An empty list is as good as
// none, so what the owner would not see as a change is none.
func same(a, b settings.Settings, key string) bool {
	return reflect.DeepEqual(a.Section(key), b.Section(key)) || len(compared(a, b, settings.Parts{key: ""})) == 0
}

// Section is a part of kontor.yaml with the draft, as text.
func (s *Service) Section(key string) (settings.Section, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.section(key)
}

// section is Section; s.mu is held.
func (s *Service) section(key string) (settings.Section, error) {
	data, err := s.file()
	if err != nil {
		return settings.Section{}, err
	}
	fresh, err := settings.Patch(data, s.parts)
	if err != nil {
		return settings.Section{}, err
	}
	return settings.SectionOf(fresh, key)
}

// StageSection takes the text of a whole section into the draft. stamp is that
// of the Section the owner started from.
func (s *Service) StageSection(key, text, stamp string) error {
	// Compared and taken under one lock: two windows may save at once.
	s.mu.Lock()
	defer s.mu.Unlock()
	have, err := s.section(key)
	if err != nil {
		return errors.Join(err, ErrUnread)
	}
	if have.Stamp != stamp {
		return ErrOutdated
	}

	data, err := s.file()
	if err != nil {
		return err
	}
	parts := maps.Clone(s.parts)
	parts[key] = strings.ReplaceAll(text, "\r\n", "\n")
	fresh, err := settings.Patch(data, parts)
	if err != nil {
		return err
	}
	// It has to be found again as it is.
	if _, err := settings.SectionOf(fresh, key); err != nil {
		return err
	}
	return s.keepText(data, parts, key, text == have.Text)
}

// keepText is keep for a text of the owner; ErrComments if it is no change but
// was not sent as it stood.
func (s *Service) keepText(data []byte, parts settings.Parts, key string, asItWas bool) error {
	was := s.parts[key]
	if err := s.keep(data, parts); err != nil {
		return err
	}
	if !asItWas && s.parts[key] == "" && was == "" {
		return settings.ErrComments
	}
	return nil
}

// AddLibrary takes one more library of audiobooks into the draft, with the
// path rules of the example.
func (s *Service) AddLibrary(name, folder, trash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, set, err := s.draft(s.parts)
	if err != nil {
		return err
	}
	entry, err := settings.NewBooks(strings.TrimSpace(name), strings.TrimSpace(folder), strings.TrimSpace(trash))
	if err != nil {
		return err
	}
	return s.change(func(edit func([]string, *yaml.Node) error) error {
		return edit([]string{settings.LibrariesKey, strconv.Itoa(len(set.Libraries))}, entry)
	})
}

// RemoveLibrary takes the library of this number and name out of the draft. Its
// files stay. ErrOutdated if the number is another's by now.
func (s *Service) RemoveLibrary(number int, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, set, err := s.draft(s.parts)
	if err != nil {
		return err
	}
	if number < 0 || number >= len(set.Libraries) {
		return ErrNoLibrary
	}
	if set.Libraries[number].Name != name {
		return ErrOutdated
	}
	return s.change(func(edit func([]string, *yaml.Node) error) error {
		return edit([]string{settings.LibrariesKey, strconv.Itoa(number)}, nil)
	})
}

// Drop takes one change out of the draft, a section or a key.
func (s *Service) Drop(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.keys[key]; ok {
		delete(s.keys, key)
		s.changed()
		return nil
	}
	data, err := s.file()
	if err != nil {
		return err
	}
	parts := maps.Clone(s.parts)
	delete(parts, key)
	return s.keep(data, parts)
}

// DropAll empties the draft.
func (s *Service) DropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
}

func (s *Service) clear() {
	s.parts, s.bases, s.keys = settings.Parts{}, map[string]string{}, map[string]string{}
	s.changed()
}

// Save writes the draft the owner saw, that of stamp, and has Kontor restart.
// confirm is asked first if a change is guarded.
func (s *Service) Save(stamp int, confirm func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := s.plan()
	if err != nil {
		return err
	}
	if plan.Stamp != stamp || plan.Stale() {
		return ErrOutdated
	}
	if len(plan.Changes) == 0 {
		return nil
	}
	if plan.Guarded() {
		if err := confirm(); err != nil {
			return err
		}
	}

	sealed, err := s.sealed()
	if err != nil {
		return err
	}
	// The keys first: should kontor.yaml fail then, all can be saved again.
	if len(sealed) > 0 {
		if err := s.store.Put(sealed); err != nil {
			return err
		}
	}
	if len(s.parts) > 0 {
		if err := s.write(); err != nil {
			return err
		}
	}
	s.clear()
	s.restart()
	return nil
}

// write puts the draft into kontor.yaml, on trial.
func (s *Service) write() error {
	data, err := s.file()
	if err != nil {
		return err
	}
	fresh, _, err := s.draft(s.parts)
	if err != nil {
		return err
	}
	return settings.Replace(s.dir, data, fresh, s.now())
}

// sealed are the changed keys, encrypted; an empty one is to go.
func (s *Service) sealed() (map[string][]byte, error) {
	out := map[string][]byte{}
	for name, value := range s.keys {
		if value == "" {
			out[name] = nil
			continue
		}
		sealed, err := s.keyring.vault.Seal(name, value)
		if err != nil {
			return nil, err
		}
		out[name] = sealed
	}
	return out, nil
}

// StageKey takes a key of another service into the draft; "" removes it.
func (s *Service) StageKey(name, value string) error {
	value = strings.TrimSpace(value)
	if !slices.Contains(s.keyring.names, name) || len(value) > maxKey || strings.ContainsAny(value, "\r\n") {
		return ErrBadKey
	}
	if value != "" && !s.CanKeep() {
		return ErrNoKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if from := s.keyring.from[name]; value == "" && from != FromStore && from != FromLost {
		delete(s.keys, name) // none is stored
	} else {
		s.keys[name] = value
	}
	s.changed()
	return nil
}

// TakenBack is why the last saved settings were taken back, or "".
func (s *Service) TakenBack() string { return settings.TakenBack(s.dir) }

// Forget ends the word about that.
func (s *Service) Forget() error { return settings.Forget(s.dir) }
