package setup

import (
	"reflect"
	"slices"

	"kontor/internal/settings"
)

// What says what a change is about.
type What string

const (
	WhatField   What = "field"   // Path, Was, Now
	WhatRules   What = "rules"   // Path; the rules are too long to show
	WhatLibrary What = "library" // Was is gone, or Now is new
	WhatKey     What = "key"     // Path; its value is not shown
	WhatKeyGone What = "keygone"
)

// Change is one change of the draft as the owner reads it.
type Change struct {
	What     What
	Key      string // for Drop
	Path     string
	Was, Now string
	Watch    settings.Watch
	Stale    bool // kontor.yaml was changed there since
}

// Plan is the draft.
type Plan struct {
	Changes []Change
	Stamp   int
}

// Guarded says whether saving asks for the password.
func (p Plan) Guarded() bool {
	return slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Watch == settings.Guarded })
}

// Stale says whether kontor.yaml was changed where the draft is.
func (p Plan) Stale() bool {
	return slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Stale })
}

// Plan returns the draft.
func (s *Service) Plan() (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plan()
}

// Count is how many sections and keys the draft changes. Every page asks it, so
// it does not wait for who holds the draft and asks the disks.
func (s *Service) Count() int { return int(s.count.Load()) }

func (s *Service) plan() (Plan, error) {
	out := Plan{Stamp: s.stamp}
	if len(s.parts) > 0 {
		data, err := s.file()
		if err != nil {
			return out, err
		}
		was, err := settings.Check(s.dir, data)
		if err != nil {
			return out, err
		}
		_, now, err := s.draft(s.parts)
		if err != nil {
			return out, err
		}
		out.Changes = compared(was, now, s.parts)
		for i, change := range out.Changes {
			out.Changes[i].Stale = settings.RawSection(data, change.Key) != s.bases[change.Key]
		}
	}
	for _, name := range s.keyring.names {
		value, changed := s.keys[name]
		if !changed {
			continue
		}
		what := WhatKey
		if value == "" {
			what = WhatKeyGone
		}
		out.Changes = append(out.Changes, Change{What: what, Key: name, Path: name, Watch: settings.Guarded})
	}
	return out, nil
}

// compared lists what differs in the sections parts name.
func compared(was, now settings.Settings, parts settings.Parts) (out []Change) {
	for _, field := range settings.Fields() {
		if _, named := parts[field.Key()]; named {
			out = append(out, differs(field, was.Value(field.Path), now.Value(field.Path))...)
		}
	}
	if _, named := parts[settings.LibrariesKey]; named {
		out = append(out, comparedLibraries(was, now)...)
	}
	for _, key := range []string{settings.PathsKey, settings.TagsKey, settings.ArtistsKey} {
		if _, named := parts[key]; named {
			out = append(out, Change{What: WhatRules, Key: key, Path: key})
		}
	}
	return out
}

func differs(field settings.Field, was, now string) []Change {
	if was == now {
		return nil
	}
	return []Change{{What: WhatField, Key: field.Key(), Path: field.Path, Was: was, Now: now, Watch: field.Watch}}
}

// comparedLibraries tells which came and went, by their names, and what is
// different in the others. Under another name it is another library.
func comparedLibraries(was, now settings.Settings) (out []Change) {
	named := func(in []settings.Library, name string) int {
		return slices.IndexFunc(in, func(one settings.Library) bool { return one.Name == name })
	}
	change := Change{What: WhatLibrary, Key: settings.LibrariesKey, Path: settings.LibrariesKey, Watch: settings.Guarded}
	for _, library := range was.Libraries {
		if named(now.Libraries, library.Name) < 0 {
			gone := change
			gone.Was = library.Name
			out = append(out, gone)
		}
	}
	for i, library := range now.Libraries {
		old := named(was.Libraries, library.Name)
		if old < 0 {
			come := change
			come.Now = library.Name
			out = append(out, come)
			continue
		}
		before := settings.BookFields(old)
		for n, field := range settings.BookFields(i) {
			out = append(out, differs(field, was.Value(before[n].Path), now.Value(field.Path))...)
		}
		if !reflect.DeepEqual(was.Libraries[old].Paths, library.Paths) {
			out = append(out, Change{What: WhatRules, Key: settings.LibrariesKey, Path: settings.LibrariesKey, Now: library.Name})
		}
	}
	return out
}

// Key is a key of another service as its field shows it.
type Key struct {
	Name    string
	From    From
	Pending What // WhatKey or WhatKeyGone if the draft changes it, else ""
}

// KeyList are the keys, never their values.
func (s *Service) KeyList() (out []Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range s.keyring.names {
		key := Key{Name: name, From: s.keyring.from[name]}
		if value, changed := s.keys[name]; changed && value == "" {
			key.Pending = WhatKeyGone
		} else if changed {
			key.Pending = WhatKey
		}
		out = append(out, key)
	}
	return out
}

// CanKeep says whether keys can be stored.
func (s *Service) CanKeep() bool { return !s.keyring.vault.State().Locks() }
