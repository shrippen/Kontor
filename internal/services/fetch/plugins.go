package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"kontor/internal/crypto"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// KeyState says what the key for secrets is good for.
type KeyState string

const (
	KeyOK      KeyState = ""
	KeyMissing KeyState = "missing"
	KeyWeak    KeyState = "weak"
	KeyWrong   KeyState = "wrong" // a stored secret does not open with it
)

// Locks says whether secrets cannot be stored.
func (k KeyState) Locks() bool { return k == KeyMissing || k == KeyWeak }

const (
	// sealName keeps the access of one plugin from passing for another's.
	sealName = "plugin/"
	// maxValue is how long a setting may be, in bytes.
	maxValue = 4 << 10
)

var (
	// ErrNoKey means secrets cannot be stored or read.
	ErrNoKey = model.Unavailable("set KONTOR_SECRET_KEY to a key made with \"openssl rand -base64 32\"")
	// ErrNoPlugin means there is no such plugin, or it cannot do this.
	ErrNoPlugin = model.NotFound("there is no such plugin, or it cannot do this")
)

// source is one plugin and what Kontor knows of it since it was read.
type source struct {
	plugin plugin.Plugin
	about  plugin.Description
	failed string        // why it could not describe itself
	slot   chan struct{} // held while it fetches
	login  Login
}

func (src *source) can(c plugin.Capability) bool {
	return src.failed == "" && slices.Contains(src.about.Capabilities, c)
}

// openBox makes the box of the key, or says why there is none.
func openBox(secret string) (*crypto.Box, KeyState) {
	if secret == "" {
		return nil, KeyMissing
	}
	box, err := crypto.New(secret)
	if err != nil {
		return nil, KeyWeak
	}
	return box, KeyOK
}

// Reload reads the plugin folder again, beside the caller.
func (s *Service) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loading {
		return
	}
	s.loading = true
	s.start(func(ctx context.Context) {
		found, broken := s.read(ctx)

		s.mu.Lock()
		for name, src := range found {
			// A running fetch and sign-in stay the plugin's.
			if old, ok := s.sources[name]; ok {
				src.slot, src.login = old.slot, old.login
			}
		}
		s.sources, s.broken, s.loading = found, broken, false
		s.mu.Unlock()
		s.poke()
	})
}

// read finds the plugins and asks each what it is.
func (s *Service) read(ctx context.Context) (map[string]*source, string) {
	plugins, err := plugin.Find(s.dir)
	broken := ""
	if err != nil {
		slog.Warn("read the plugins", "err", err)
		broken = short(err.Error())
	}

	out := map[string]*source{}
	for _, p := range plugins {
		src := &source{plugin: p, slot: make(chan struct{}, 1)}
		if src.about, err = p.Describe(ctx); err != nil {
			slog.Warn("a plugin does not describe itself", "plugin", p.Name, "err", short(err.Error()))
			src.failed = short(err.Error())
		}
		if err := s.plugins.Add(p.Name); err != nil {
			slog.Error("store a plugin", "plugin", p.Name, "err", err)
		}
		out[p.Name] = src
	}
	return out, broken
}

// ordered returns the plugins that are there, in the owner's order; s.mu is
// held.
func (s *Service) ordered() ([]model.PluginRow, error) {
	rows, err := s.plugins.All()
	return slices.DeleteFunc(rows, func(row model.PluginRow) bool { return s.sources[row.Name] == nil }), err
}

// openLanes are the lanes that have a plugin to work with; s.mu is held.
func (s *Service) openLanes() (map[string]bool, error) {
	rows, err := s.ordered()
	open := map[string]bool{}
	for _, row := range rows {
		src := s.sources[row.Name]
		if !row.Enabled || !src.can(plugin.CanFetch) {
			continue
		}
		open[row.Name] = true
		if src.can(plugin.CanSearch) {
			open[""] = true
		}
	}
	return open, err
}

// inOrder names the plugins "one after the other" asks (P-03).
func (s *Service) inOrder() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.ordered()
	if err != nil {
		slog.Error("read the order of the plugins", "err", err)
	}
	var out []string
	for _, row := range rows {
		if src := s.sources[row.Name]; row.Enabled && src.can(plugin.CanFetch) && src.can(plugin.CanSearch) {
			out = append(out, row.Name)
		}
	}
	return out
}

// usable returns a plugin that can fetch now.
func (s *Service) usable(name string) (*source, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.sources[name]
	if src == nil || !src.can(plugin.CanFetch) {
		return nil, false
	}
	return src, true
}

func (s *Service) source(name string) (*source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if src := s.sources[name]; src != nil {
		return src, nil
	}
	return nil, ErrNoPlugin
}

// keptAccess is what is sealed of a plugin.
type keptAccess struct {
	Session  string            `json:"session,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
}

// unseal reads the stored access of a plugin; none is empty.
func (s *Service) unseal(name string, sealed []byte) (keptAccess, error) {
	out := keptAccess{}
	if len(sealed) == 0 {
		return out, nil
	}
	if s.box == nil {
		return out, ErrNoKey
	}
	text, err := s.box.Open(sealName+name, sealed)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(text), &out)
}

func (s *Service) stored(name string) (keptAccess, error) {
	rows, err := s.plugins.All()
	if err != nil {
		return keptAccess{}, err
	}
	for _, row := range rows {
		if row.Name == name {
			return s.unseal(name, row.Access)
		}
	}
	return keptAccess{}, nil
}

// access is what goes along with a request to a plugin.
func (s *Service) access(src *source) (plugin.Access, error) {
	stored, err := s.stored(src.plugin.Name)
	if err != nil {
		return plugin.Access{}, err
	}
	out := plugin.Access{Session: stored.Session, Settings: stored.Settings}
	for _, field := range src.about.Fields {
		if !field.Secret {
			out.Open = append(out.Open, field.Key)
		}
	}
	return out, nil
}

// keep changes the stored access of a plugin and seals it. One stored with
// another key is replaced.
func (s *Service) keep(name string, change func(*keptAccess)) error {
	if s.box == nil {
		return ErrNoKey
	}
	s.saving.Lock()
	defer s.saving.Unlock()

	stored, err := s.stored(name)
	if errors.Is(err, crypto.ErrOpen) {
		stored = keptAccess{}
	} else if err != nil {
		return err
	}
	change(&stored)
	text, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	return s.plugins.SetAccess(name, s.box.Seal(sealName+name, string(text)))
}

// Save stores the settings of the form. An empty secret leaves the stored
// one; another empty field clears it.
func (s *Service) Save(name string, values map[string]string) error {
	src, err := s.source(name)
	if err != nil {
		return err
	}
	for _, field := range src.about.Fields {
		if len(strings.TrimSpace(values[field.Key])) > maxValue {
			return fmt.Errorf("%w: %s", ErrLong, short(field.Label))
		}
	}
	return s.keep(name, func(kept *keptAccess) {
		settings := map[string]string{}
		for _, field := range src.about.Fields {
			value := strings.TrimSpace(values[field.Key])
			if value == "" && field.Secret {
				value = kept.Settings[field.Key]
			}
			if value != "" {
				settings[field.Key] = value
			}
		}
		kept.Settings = settings
	})
}

// Forget removes the session and the settings of a plugin; that needs no
// key. During a sign-in it is refused: that would store them again.
func (s *Service) Forget(name string) error {
	src, err := s.source(name)
	if err != nil {
		return err
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	running := src.login.State == LoginRunning
	s.mu.Unlock()
	if running {
		return ErrNotNow
	}
	return s.plugins.SetAccess(name, nil)
}

// Direction moves a plugin in the order.
type Direction int

const (
	Up   Direction = -1
	Down Direction = 1
)

// Move swaps a plugin with its neighbour.
func (s *Service) Move(name string, way Direction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.ordered()
	if err != nil {
		return err
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Name
	}
	at := slices.Index(names, name)
	if at < 0 {
		return ErrNoPlugin
	}
	if other := at + int(way); other >= 0 && other < len(names) {
		names[at], names[other] = names[other], names[at]
	}
	return s.plugins.Order(names)
}

// Use says whether a plugin is asked.
type Use = repos.Use

const (
	Off = repos.Off
	On  = repos.On
)

// Enable turns a plugin on or off.
func (s *Service) Enable(name string, use Use) error {
	err := s.plugins.Enable(name, use)
	s.poke()
	return err
}

// LoginState is how far a sign-in is.
type LoginState string

const (
	LoginNone    LoginState = ""
	LoginRunning LoginState = "running"
	LoginFailed  LoginState = "failed"
)

// Login is a sign-in in progress: what the plugin wants the user to do.
type Login struct {
	State  LoginState
	URL    string
	Link   bool // URL is an address a page may link to
	Code   string
	Failed string
}

// SignIn starts the sign-in of a plugin beside the caller.
func (s *Service) SignIn(name string) error {
	if s.box == nil {
		return ErrNoKey
	}
	src, err := s.source(name)
	if err != nil {
		return err
	}
	access, err := s.access(src)
	// A sign-in replaces what another key sealed.
	if errors.Is(err, crypto.ErrOpen) {
		access, err = plugin.Access{}, nil
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !src.can(plugin.CanAuth) || src.login.State == LoginRunning {
		return ErrNoPlugin
	}
	src.login = Login{State: LoginRunning}
	s.start(func(ctx context.Context) { s.signIn(ctx, name, src.plugin, access) })
	return nil
}

func (s *Service) signIn(ctx context.Context, name string, p plugin.Plugin, access plugin.Access) {
	session, err := p.Auth(ctx, access, func(prompt plugin.Prompt) {
		login := Login{State: LoginRunning, URL: address(prompt.URL), Link: true, Code: short(prompt.Code)}
		if login.URL == "" {
			login.URL, login.Link = short(prompt.URL), false
		}
		s.setLogin(name, login)
	})
	if err == nil {
		err = s.keep(name, func(kept *keptAccess) { kept.Session = session })
	}
	if err != nil {
		// Not logged: the plugin may name a session Kontor does not know.
		slog.Warn("a sign-in failed", "plugin", name)
		s.setLogin(name, Login{State: LoginFailed, Failed: short(err.Error())})
		return
	}
	s.setLogin(name, Login{})
}

func (s *Service) setLogin(name string, login Login) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if src := s.sources[name]; src != nil {
		src.login = login
	}
}
