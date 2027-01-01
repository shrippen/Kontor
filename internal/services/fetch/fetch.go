// Package fetch gets albums through plugins (P-01 to P-07):
//
//	downloads ─► lane per plugin, one for "one after the other" ─► run:
//	  search ─► in the library already? ─► fetch into <staging>/<id>
//	  ─► check ─┬─ good ─► inbox auto/<Artist> - <Title>
//	            └─ not ──► held: the files stay until the owner decides,
//	                       or a later plugin brings a whole album
//
// A plugin is not trusted: the driver shuts it in, so that it reaches its own
// folder and the one it loads into, not Kontor's settings or the music, and
// all it delivers is checked. No page waits for one.
package fetch

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"unicode"

	"kontor/internal/crypto"
	"kontor/internal/drivers/plugin"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
)

var (
	// ErrReadOnly means nothing may be handed over now.
	ErrReadOnly = model.Unavailable("nothing is fetched while read_only is on")
	// ErrBusy means the download is just going into the inbox.
	ErrBusy = model.Unavailable("this download is just going into the inbox")
	// ErrLong means a setting is longer than one may be.
	ErrLong = model.BadInput("this setting is too long")
	// ErrNotNow means the download is in no state for this.
	ErrNotNow = model.Unavailable("this download cannot do that now")
)

// ErrNoDownload means there is no download with this number.
var ErrNoDownload = repos.ErrNoDownload

// maxShown is how much of a plugin's text is kept and shown, in characters.
const maxShown = 200

// Mode says whether downloads start.
type Mode int

const (
	ReadOnly Mode = iota
	Fetching
)

// Namer makes the name of one folder of two parts and an end, as the rules
// of the paths do: ("AC/DC", "Live", " (2)") -> "AC_DC - Live (2)".
type Namer func(first, second, end string) string

// Parts is what the service is made of.
type Parts struct {
	Downloads *repos.Downloads
	Plugins   *repos.Plugins
	Albums    *repos.Albums
	Matches   *repos.Matches
	Changes   *change.Service
	Inbox     files.Folders // to see what a crash left there
	Name      Namer
	Dir       string // the plugins
	Staging   string // an absolute path
	Secret    string // of the environment; "" if none
	Mode      Mode
	// Keep are the folders no plugin may see: settings, database, music.
	Keep []string
}

// Service gets albums.
type Service struct {
	downloads *repos.Downloads
	plugins   *repos.Plugins
	albums    *repos.Albums
	matches   *repos.Matches
	changes   *change.Service
	name      Namer
	dir       string
	staging   plugin.Staging
	staged    files.Folders // the staging folder alone, to check downloads
	folders   files.Folders
	box       *crypto.Box // nil without a usable key
	key       KeyState
	mode      Mode
	exposed   error // why plugins are not fully walled in, set at the start
	wake      chan struct{}
	saving    sync.Mutex // one change of a plugin's sealed access at a time
	wg        sync.WaitGroup

	mu      sync.Mutex // guards all below
	ctx     context.Context
	closed  bool
	sources map[string]*source
	broken  string // plugins that could not be read
	loading bool
	settled bool // what ran before the start is sorted out
	running map[int64]*working
	lanes   map[string]bool // busy ones; "" is "one after the other"
	found   search
	asking  int // searches of the owner under way, older ones too
	stills  int // who waits for the plugins to rest; no download starts then
}

// working is what works on a download now: a run, or a handover the owner asked
// for. That may begin while the run that held the files still ends.
type working struct {
	cancel context.CancelFunc // nil once it can no longer stop
}

// New returns the service.
func New(parts Parts) *Service {
	s := &Service{
		downloads: parts.Downloads, plugins: parts.Plugins, albums: parts.Albums, matches: parts.Matches,
		changes: parts.Changes, name: parts.Name, dir: parts.Dir, mode: parts.Mode,
		staging: plugin.NewStaging(parts.Staging), staged: files.Folders{model.RootStaging: parts.Staging}, folders: parts.Inbox,
		wake: make(chan struct{}, 1), ctx: context.Background(),
		sources: map[string]*source{}, running: map[int64]*working{}, lanes: map[string]bool{},
	}
	s.box, s.key = openBox(parts.Secret)
	s.exposed = plugin.CheckWalls(parts.Keep...)
	return s
}

// Serve reads the plugins and starts downloads until ctx ends; it returns
// once no plugin of its runs is left.
func (s *Service) Serve(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	if s.exposed != nil {
		slog.Warn("plugins are not fully walled in", "err", s.exposed)
	}

	// Without settle nothing is put back in line: a new try could remove
	// files that wait for the owner.
	if err := s.settle(); err != nil {
		slog.Error("settle interrupted downloads", "err", err)
	} else if err := s.downloads.Requeue(); err != nil {
		slog.Error("requeue downloads", "err", err)
	}
	s.mu.Lock()
	s.settled = true
	s.mu.Unlock()
	s.Reload()
	for {
		if err := s.dispatch(ctx); err != nil {
			slog.Error("start downloads", "err", err)
		}
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.closed = true
			s.mu.Unlock()
			s.wg.Wait()
			return
		case <-s.wake:
		}
	}
}

// poke has Serve look for work.
func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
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

// dispatch starts the oldest waiting download of every free lane.
func (s *Service) dispatch(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode == ReadOnly || s.loading || s.stills > 0 || ctx.Err() != nil {
		return nil
	}
	open, err := s.openLanes()
	if err != nil {
		return err
	}
	all, err := s.downloads.All()
	if err != nil {
		return err
	}

	for _, d := range all {
		if _, runs := s.running[d.ID]; runs || d.State != model.DownloadWaiting || !open[d.Plugin] || s.lanes[d.Plugin] {
			continue
		}
		moved, err := s.downloads.Move(d.ID, model.DownloadRunning, model.DownloadWaiting)
		if err != nil {
			return err
		}
		if !moved {
			continue
		}
		d.State = model.DownloadRunning
		run, cancel := context.WithCancel(ctx)
		mine := &working{cancel}
		s.running[d.ID], s.lanes[d.Plugin] = mine, true
		s.start(func(context.Context) {
			defer s.finish(d, mine)
			defer cancel()
			s.run(run, d)
		})
	}
	return nil
}

// finish frees the lane of a run and drops the files of a download deleted
// while it ran.
func (s *Service) finish(d model.Download, mine *working) {
	s.mu.Lock()
	s.leave(d.ID, mine)
	delete(s.lanes, d.Plugin)
	s.mu.Unlock()

	if _, err := s.downloads.Get(d.ID); errors.Is(err, repos.ErrNoDownload) {
		s.drop(d.ID)
	}
	s.poke()
}

// leave takes what ended out of running, unless something else works on the
// download by now: that still guards its files. s.mu is held.
func (s *Service) leave(id int64, mine *working) {
	if s.running[id] == mine {
		delete(s.running, id)
	}
}

func (s *Service) drop(id int64) {
	if err := s.staging.Drop(id); err != nil {
		slog.Error("remove a download", "id", id, "err", err)
	}
}

// Pause stops a download; it waits for Resume.
func (s *Service) Pause(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settled {
		return ErrNotNow
	}
	now, runs := s.running[id]
	if runs && now.cancel == nil {
		return ErrBusy
	}
	moved, err := s.downloads.Move(id, model.DownloadPaused, model.DownloadWaiting, model.DownloadRunning)
	if err != nil {
		return err
	}
	if !moved {
		return ErrNotNow
	}
	if runs {
		now.cancel()
	}
	return nil
}

// Resume puts a paused download back in line.
func (s *Service) Resume(id int64) error {
	_, err := s.downloads.Move(id, model.DownloadWaiting, model.DownloadPaused)
	s.poke()
	return err
}

// Retry starts a failed or held download again; what it held goes.
func (s *Service) Retry(id int64) error {
	d, err := s.downloads.Get(id)
	if err != nil {
		return err
	}
	err = s.downloads.Restart(id, model.DownloadNote{Anyway: d.Note.Anyway}, model.DownloadFailed, model.DownloadHeld)
	s.poke()
	return err
}

// Anyway fetches although the library has the album.
func (s *Service) Anyway(id int64) error {
	err := s.downloads.Restart(id, model.DownloadNote{Anyway: true}, model.DownloadFailed)
	s.poke()
	return err
}

// Delete forgets a download and removes what it loaded.
func (s *Service) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, runs := s.running[id]
	if runs && now.cancel == nil {
		return ErrBusy
	}
	if err := s.downloads.Delete(id); err != nil {
		return err
	}
	// A run drops its folder itself, once its plugin is gone.
	if runs {
		now.cancel()
		return nil
	}
	s.drop(id)
	return nil
}

// short makes foreign text fit for a page or a log: one line, maxShown
// characters.
func short(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, model.Visible(text))
	if model.Shorten(text, maxShown) != text {
		return model.Shorten(text, maxShown-1) + "…"
	}
	return text
}
