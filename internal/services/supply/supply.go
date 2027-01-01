// Package supply gets the plugins from the releases of a repository on the
// owner's Git server (#478), and puts a version in place when they say so.
//
//	Look ─► releases ─► the newest package of each plugin ─► offers
//	Install ─► package + sum ─► unpacked beside ─► describe, walled in ─► swap
//
// What is in place stays until the new version has answered.
package supply

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"kontor/internal/crypto"
	"kontor/internal/drivers/forge"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
)

const (
	// storeName is the source among the sealed secrets; sealName keeps it from
	// passing for another.
	storeName = "plugin-source"
	sealName  = "supply/"

	// renewBefore is how long before its end an access is renewed.
	renewBefore = 2 * time.Minute
	// attemptLasts is how long the owner may take to sign in.
	attemptLasts = 10 * time.Minute
)

var (
	// ErrNoKey means the source cannot be stored or read.
	ErrNoKey = model.Unavailable("the access to the Git server cannot be kept without KONTOR_SECRET_KEY")
	// ErrNoSource means no repository was named yet.
	ErrNoSource = model.Unavailable("no repository of plugins is named")
	// ErrBusy means a version is just put in place.
	ErrBusy = model.Unavailable("a plugin is just put in place; try again in a moment")
	// ErrSwitched means another repository was named while the one before was
	// asked.
	ErrSwitched = model.Unavailable("another repository was named meanwhile")
	// ErrNoOffer means the repository has no such package.
	ErrNoOffer = model.NotFound("the repository has no package of this plugin")
	// ErrStale means a sign-in took too long or is another one.
	ErrStale = model.BadInput("this sign-in is over; start again")
	// ErrNoClient means a sign-in needs to know as whom.
	ErrNoClient = model.BadInput("the sign-in needs the ID of the application registered at the Git server")
)

// Kind is a kind of Git server, and Kinds are all there are.
type Kind = forge.Kind

var Kinds = forge.Kinds

// ErrAddress means this is no address of a repository.
var ErrAddress = forge.ErrAddress

// How is the way the access is proved.
type How string

const (
	Open   How = "open"  // nobody asks: the repository is public
	Token  How = "token" // one the owner made at the server
	SignIn How = "oauth" // Gitea and Forgejo
)

// Hows are all ways.
var Hows = []How{Token, SignIn, Open}

// Source is the repository and the access to it, all sealed together.
type Source struct {
	// ID is another for each source named: an access is for its own alone.
	ID       string      `json:"id"`
	Kind     Kind        `json:"kind"`
	Address  string      `json:"address"`
	How      How         `json:"how"`
	Token    string      `json:"token,omitempty"`
	ClientID string      `json:"client,omitempty"`
	Secret   string      `json:"secret,omitempty"`
	Grant    forge.Grant `json:"grant"`
}

// Store keeps sealed texts by name; repos.Secrets is one.
type Store interface {
	All() (map[string][]byte, error)
	Put(map[string][]byte) error
}

// Plugins is what fetches through the plugins; fetch.Service is one.
type Plugins interface {
	// Still runs work once no plugin does; none starts meanwhile.
	Still(ctx context.Context, work func() error) error
	Reload()
	// Versions are the plugins that are there, by name.
	Versions() map[string]string
}

// Parts are what the service works with.
type Parts struct {
	Store   Store
	Secret  string // KONTOR_SECRET_KEY
	Dir     string // the plugins
	Plugins Plugins
	Arch    string       // e.g. "amd64"
	HTTP    *http.Client // nil: a plain one
	Now     func() time.Time
}

// Service gets plugins.
type Service struct {
	Parts
	box      *crypto.Box // nil without a usable key
	shelf    plugin.Shelf
	shelfErr error
	wg       sync.WaitGroup
	// renewing is held while the access is read or changed: a renewed one may
	// end the one before.
	renewing sync.Mutex

	mu      sync.Mutex // guards all below
	ctx     context.Context
	closed  bool
	offers  []offer
	looked  time.Time
	looking bool
	turn    int // another for each source: what was asked before counts no more
	failed  string
	job     Job
	attempt attempt
}

type attempt struct {
	forge.Attempt
	source string // its ID: the code is for no other
	back   string
	until  time.Time
}

// New returns the service. Call Repair before the plugins are read.
func New(p Parts) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	s := &Service{Parts: p, ctx: context.Background()}
	if p.Secret != "" {
		if box, err := crypto.New(p.Secret); err == nil {
			s.box = box
		}
	}
	// Plugins work in their own folders, so theirs must hold there too.
	if dir, err := filepath.Abs(p.Dir); err == nil {
		s.Dir = dir
	}
	s.shelf, s.shelfErr = plugin.NewShelf(s.Dir)
	return s
}

// Repair ends a swap that was killed.
func (s *Service) Repair() error {
	if s.shelfErr != nil {
		return s.shelfErr
	}
	return s.shelf.Repair()
}

// Serve lets background work end with ctx; it returns once none is left.
func (s *Service) Serve(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	<-ctx.Done()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.wg.Wait()
}

// start runs work beside the caller; s.mu is held.
func (s *Service) start(work func(context.Context)) {
	if s.closed {
		return
	}
	ctx := s.ctx
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		work(ctx)
	}()
}

// source reads what is stored; ErrNoSource if nothing is.
func (s *Service) source() (Source, error) {
	all, err := s.Store.All()
	if err != nil {
		return Source{}, err
	}
	sealed := all[storeName]
	if len(sealed) == 0 {
		return Source{}, ErrNoSource
	}
	if s.box == nil {
		return Source{}, ErrNoKey
	}
	text, err := s.box.Open(sealName+storeName, sealed)
	if err != nil {
		return Source{}, err
	}
	var out Source
	return out, json.Unmarshal([]byte(text), &out)
}

func (s *Service) keep(source Source) error {
	if s.box == nil {
		return ErrNoKey
	}
	text, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return s.Store.Put(map[string][]byte{storeName: s.box.Seal(sealName+storeName, string(text))})
}

// Save names the repository. An empty token or secret leaves the stored one,
// but only for the same repository: it must not go to another server.
func (s *Service) Save(source Source) error {
	repo, err := forge.ParseRepo(source.Kind, source.Address)
	if err != nil {
		return err
	}
	source.Address, source.Grant, source.ID = repo.Address(), forge.Grant{}, rand.Text()
	if source.How == SignIn && (source.ClientID == "" || source.Kind != forge.Gitea) {
		return ErrNoClient
	}

	s.renewing.Lock()
	defer s.renewing.Unlock()
	old, err := s.source()
	if err != nil && !errors.Is(err, ErrNoSource) && !errors.Is(err, crypto.ErrOpen) {
		return err
	}
	if old.Kind == source.Kind && old.Address == source.Address && old.How == source.How {
		if source.Token == "" {
			source.Token = old.Token
		}
		if source.ClientID == old.ClientID {
			source.Grant = old.Grant
			if source.Secret == "" {
				source.Secret = old.Secret
			}
		}
	}
	if err := s.keep(source); err != nil {
		return err
	}
	s.clear()
	return nil
}

// Forget removes the source and the access. The plugins stay.
func (s *Service) Forget() error {
	s.renewing.Lock()
	defer s.renewing.Unlock()
	if err := s.Store.Put(map[string][]byte{storeName: nil}); err != nil {
		return err
	}
	s.clear()
	return nil
}

func (s *Service) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.offers, s.looked, s.failed, s.attempt = nil, time.Time{}, "", attempt{}
	s.looking = false
	s.turn++
}

// Begin starts a sign-in and returns the address where the owner says yes;
// back is the one the server sends them back to.
func (s *Service) Begin(back string) (string, error) {
	source, repo, err := s.repo()
	if err != nil {
		return "", err
	}
	if source.How != SignIn {
		return "", ErrNoClient
	}
	made := attempt{Attempt: forge.NewAttempt(), source: source.ID, back: back, until: s.Now().Add(attemptLasts)}
	s.mu.Lock()
	s.attempt = made
	s.mu.Unlock()
	return source.login(repo, back).Address(made.Attempt), nil
}

// End takes the code the server sent back with; it works once.
func (s *Service) End(ctx context.Context, state, code string) error {
	s.mu.Lock()
	made := s.attempt
	known := made.State != "" && made.State == state && s.Now().Before(made.until)
	if known {
		s.attempt = attempt{}
	}
	s.mu.Unlock()
	if !known || code == "" {
		return ErrStale
	}

	s.renewing.Lock()
	defer s.renewing.Unlock()
	source, repo, err := s.repo()
	if err != nil {
		return err
	}
	if source.ID != made.source {
		return ErrStale // another was named while this waited
	}
	grant, err := source.login(repo, made.back).Redeem(ctx, s.HTTP, code, made.Attempt)
	if err != nil {
		return err
	}
	source.Grant = grant
	return s.keep(source)
}

func (s *Service) repo() (Source, forge.Repo, error) {
	source, err := s.source()
	if err != nil {
		return source, forge.Repo{}, err
	}
	repo, err := forge.ParseRepo(source.Kind, source.Address)
	return source, repo, err
}

func (s Source) login(repo forge.Repo, back string) forge.Login {
	return forge.Login{Repo: repo, ClientID: s.ClientID, Secret: s.Secret, Return: back}
}

// access proves who asks the source with this ID, with an access that still
// holds.
func (s *Service) access(ctx context.Context, id string) (string, error) {
	s.renewing.Lock()
	defer s.renewing.Unlock()
	source, repo, err := s.repo()
	if err != nil {
		return "", err
	}
	if source.ID != id {
		return "", ErrSwitched
	}
	switch source.How {
	case Token:
		return source.Token, nil
	case Open:
		return "", nil
	}

	until := source.Grant.Until
	if source.Grant.Access != "" && (until.IsZero() || s.Now().Add(renewBefore).Before(until)) {
		return source.Grant.Access, nil
	}
	grant, err := source.login(repo, "").Renew(ctx, s.HTTP, source.Grant)
	if err != nil {
		return "", err
	}
	source.Grant = grant
	if err := s.keep(source); err != nil {
		slog.Error("keep the renewed access to the plugins", "err", err)
	}
	return grant.Access, nil
}

func (s *Service) client() (*forge.Client, error) {
	source, repo, err := s.repo()
	if err != nil {
		return nil, err
	}
	access := func(ctx context.Context) (string, error) { return s.access(ctx, source.ID) }
	return forge.New(repo, access, s.HTTP), nil
}
