package fetch

import (
	"errors"
	"fmt"
	"hash/fnv"
	"slices"

	"kontor/internal/crypto"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
)

// pastShown is how many ended downloads a page shows.
const pastShown = 50

// View is what the page shows.
type View struct {
	ReadOnly bool
	Key      crypto.State
	Loading  bool
	Exposed  bool   // plugins are not fully walled in
	Broken   string // plugins that could not be read
	Plugins  []PluginView
	Queue    []Item // waiting, paused, running
	Held     []Item
	Past     []Item // done and failed, the newest first
	Search   Results
	Busy     bool   // something may change by itself
	Stamp    string // changes when the page would look different
}

// Item is one download.
type Item struct {
	model.Download
	CanHand bool
	Have    string // folder of the library that has the album
}

// PluginView is one plugin.
type PluginView struct {
	Name, Version string
	Failed        string
	Enabled       bool
	First, Last   bool
	CanAuth       bool
	SignedIn      bool
	Kept          bool // a session or settings are stored
	Locked        bool // stored, but no key opens it
	Login         Login
	Fields        []FieldView
}

// FieldView is one setting. A secret one never has its value.
type FieldView struct {
	Key, Label string
	Secret     bool
	Set        bool
	Value      string
}

// Results is the last search.
type Results struct {
	ID            int
	Artist, Title string
	Running       bool
	Hits          []Hit
	Failed        []model.Flaw
	Better        bool // lossy hits are left out
}

// Progress is how far a running download is.
type Progress struct {
	ID    int64 `json:"id"`
	Done  int   `json:"done"`
	Total int   `json:"total"`
}

// Active lists the downloads that run or are in line: read-only, none starts.
func (s *Service) Active() ([]model.Download, error) {
	open, err := s.downloads.Open()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(open, func(d model.Download) bool {
		return d.State == model.DownloadWaiting && s.mode == ReadOnly
	}), nil
}

// View reads the page from the database and memory; no plugin is asked.
func (s *Service) View() (View, error) {
	all, err := s.downloads.All()
	if err != nil {
		return View{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	out := View{ReadOnly: s.mode == ReadOnly, Key: s.vault.State(), Loading: s.loading, Exposed: s.exposed != nil, Broken: s.broken, Search: s.results()}
	if err := s.viewPlugins(&out); err != nil {
		return out, err
	}
	out.sort(all)
	out.Stamp = stamp(out)
	return out, nil
}

// sort puts each download in its list.
func (v *View) sort(all []model.Download) {
	for _, d := range all {
		item := Item{Download: d, CanHand: canHand(d)}
		for _, flaw := range d.Note.Reasons {
			if flaw.Kind == model.FlawHave {
				item.Have = flaw.File
			}
		}
		switch d.State {
		case model.DownloadHeld:
			v.Held = append(v.Held, item)
		case model.DownloadDone, model.DownloadFailed:
			v.Past = append(v.Past, item)
		default:
			v.Queue = append(v.Queue, item)
			v.Busy = v.Busy || d.State == model.DownloadRunning || d.State == model.DownloadWaiting && !v.ReadOnly
		}
	}
	slices.Reverse(v.Past)
	v.Past = v.Past[:min(len(v.Past), pastShown)]
}

// viewPlugins adds the plugins; s.mu is held.
func (s *Service) viewPlugins(out *View) error {
	rows, err := s.ordered()
	if err != nil {
		return err
	}
	for i, row := range rows {
		src := s.sources[row.Name]
		kept, err := s.unseal(row.Name, row.Access)
		if errors.Is(err, crypto.ErrOpen) {
			out.Key = crypto.KeyWrong
		} else if err != nil && !errors.Is(err, ErrNoKey) {
			return err
		}

		view := PluginView{Name: row.Name, Version: short(src.about.Version), Failed: src.failed, Enabled: row.Enabled,
			First: i == 0, Last: i == len(rows)-1, CanAuth: src.can(plugin.CanAuth), SignedIn: kept.Session != "", Kept: len(row.Access) > 0,
			Locked: err != nil, Login: src.login}
		for _, field := range src.about.Fields {
			value := kept.Settings[field.Key]
			shown := FieldView{Key: field.Key, Label: short(field.Label), Secret: field.Secret, Set: value != ""}
			if !field.Secret {
				shown.Value = value
			}
			view.Fields = append(view.Fields, shown)
		}
		out.Plugins = append(out.Plugins, view)
		out.Busy = out.Busy || src.login.State == LoginRunning
	}
	out.Busy = out.Busy || out.Loading || out.Search.Running
	return nil
}

// stamp sums up what a page shows, progress aside.
func stamp(v View) string {
	sum := fnv.New64a()
	fmt.Fprint(sum, v.Loading, v.Key, v.Search.ID, v.Search.Running, len(v.Search.Hits), len(v.Search.Failed))
	for _, p := range v.Plugins {
		fmt.Fprint(sum, p.Name, p.Enabled, p.Login, p.SignedIn, p.Kept)
	}
	for _, list := range [][]Item{v.Queue, v.Held, v.Past} {
		for _, item := range list {
			fmt.Fprint(sum, item.ID, item.State, item.Artist, item.Title)
		}
	}
	return fmt.Sprintf("%x", sum.Sum64())
}

// Running is the progress of what runs, and the stamp of the page.
func (s *Service) Running() (string, []Progress, error) {
	view, err := s.View()
	out := []Progress{}
	for _, item := range view.Queue {
		if item.State == model.DownloadRunning {
			out = append(out, Progress{ID: item.ID, Done: item.Done, Total: item.Total})
		}
	}
	return view.Stamp, out, err
}
