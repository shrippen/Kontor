package main

// Here and in the other wire*.go all parts are made and tied together. Here are
// the names of all environment variables.

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/lyrics"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/auth"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	lyricsrv "kontor/internal/services/lyrics"
	"kontor/internal/services/menu"
	"kontor/internal/services/originals"
	"kontor/internal/services/prepare"
	"kontor/internal/services/setup"
	"kontor/internal/services/supply"
	"kontor/internal/services/waiting"
	"kontor/internal/settings"
	"kontor/internal/web"
)

// Every environment variable of the program. Those with a key, a token, a login
// or an address are secrets: only ever in the environment and in memory.
const (
	configEnv = "KONTOR_CONFIG"
	secretEnv = "KONTOR_SECRET_KEY"

	lastfmKeyEnv    = "KONTOR_LASTFM_KEY"
	acoustidKeyEnv  = "KONTOR_ACOUSTID_KEY"
	acoustidUserEnv = "KONTOR_ACOUSTID_USER_KEY"
	discogsEnv      = "KONTOR_DISCOGS_TOKEN"

	ticketmasterKeyEnv = "KONTOR_TICKETMASTER_KEY"

	// notifyEnv is where messages go (B-04), an Apprise or webhook address.
	notifyEnv = "KONTOR_NOTIFY_URL"

	navidromeUserEnv     = "KONTOR_NAVIDROME_USER"
	navidromePasswordEnv = "KONTOR_NAVIDROME_PASSWORD"

	oidcSecretEnv = "KONTOR_OIDC_SECRET"
)

// keyEnvs are the secrets the owner may also enter on the page of the settings.
// One in the environment goes before.
var keyEnvs = []string{lastfmKeyEnv, acoustidKeyEnv, acoustidUserEnv, discogsEnv, ticketmasterKeyEnv, notifyEnv,
	navidromeUserEnv, navidromePasswordEnv, oidcSecretEnv}

const (
	defaultConfig = "/config"
	dbName        = "kontor.db"
	backupDir     = "backups" // in the config folder, as those below
	pluginDir     = "plugins"
	stagingDir    = "staging"
	workDir       = "work" // see model.RootWork

	headerTimeout = 10 * time.Second
	// idleTimeout closes an unused connection. Longer than Caddy (2 min) and
	// Traefik (90 s) keep one, so the proxy closes first: a request it sends
	// on a connection just closed here would end in a 502.
	idleTimeout = 3 * time.Minute
)

// app is everything wired together.
type app struct {
	// libraries has the services of all libraries; changes is that of the music.
	libraries change.Libraries

	set       settings.Settings
	config    string // the folder of kontor.yaml
	db        *sql.DB
	backups   string
	changes   *change.Service
	inbox     *inbox.Service
	prep      *prepare.Planner // plans the imports of the inbox
	library   *library.Service
	albumCare *albumcare.Service // runs over many albums of the library
	books     *books.Service
	care      *bookcare.Care // of the shelves of books
	originals *originals.Service
	history   *history.Service
	health    *health.Service
	// outside are the services that are set up.
	outside *outsideServices
	// backedUp tells measure that backup has looked.
	backedUp chan struct{}
	machine  atomic.Pointer[health.Machine] // nil: askMachine has not ended
	fetch    *fetch.Service
	supply   *supply.Service
	queue    *jobs.Queue
	// examples works out what the path rules show, also while read-only.
	examples *jobs.Queue
	lyrics   *lyricsrv.Service
	// words asks the sources of lyrics and writes what is chosen.
	words *jobs.Queue
	// sweeps searches the lyrics of many albums; a single search does not wait.
	sweeps *jobs.Queue
	// runs change many albums one after the other; that takes long.
	runs *jobs.Queue
	// pictureLooks searches for pictures, also while read-only.
	pictureLooks *jobs.Queue
	// trashLooks looks what lies in the trashes, also while read-only.
	trashLooks *jobs.Queue
	// measures recomputes the loudness of albums (Z-04); it only reads.
	measures *jobs.Queue
	bookQueues
	due map[string]chan struct{} // has a library of them read again
	outsideSearch
	entries  *waiting.Service
	setup    *setup.Service
	keys     *setup.Ring
	again    chan struct{} // has serve end and the program start anew
	auth     *auth.Service
	refresh  *library.Refresh // nil: Navidrome is not told
	source   *musicbrainz.Client
	rescans  chan struct{}  // has the libraries read again before their time
	running  sync.WaitGroup // what serve has started and waits for
	repaired chan struct{}  // closed once the music is repaired; nil: nothing was
	chores   chores         // the runs Kontor does by itself that are at work
}

// bookQueues hold what is asked for of the audiobooks; none waits for another.
type bookQueues struct {
	joins *jobs.Queue // joining and storing
	asks  *jobs.Queue // what Audible and MusicBrainz are asked
	fixes *jobs.Queue // what is put right in the libraries
	looks *jobs.Queue // what lies around the books; it only reads
	// checks decodes the originals and their books; it only reads.
	checks *jobs.Queue
}

func newBookQueues() bookQueues {
	return bookQueues{jobs.New(), jobs.New(), jobs.New(), jobs.New(), jobs.New()}
}

func configDir() string {
	if dir := os.Getenv(configEnv); dir != "" {
		return dir
	}
	return defaultConfig
}

// readConfig reads kontor.yaml and its rules.
func readConfig(dir string) (settings.Settings, prepare.Rules, map[string]*paths.Rules, error) {
	set, err := settings.Load(dir)
	if err != nil {
		return set, prepare.Rules{}, nil, err
	}
	rules, err := readRules(set)
	if err != nil {
		return set, rules, nil, fmt.Errorf("%s: %w", settings.FileName, err)
	}
	bookRules, err := readBookRules(set)
	if err != nil {
		return set, rules, nil, fmt.Errorf("%s: %w", settings.FileName, err)
	}
	return set, rules, bookRules, nil
}

// base is what more than one part of the wiring uses.
type base struct {
	db      *sql.DB
	dir     string // the folder of kontor.yaml
	set     settings.Settings
	folders files.Folders
	rules   prepare.Rules
	queue   *jobs.Queue     // what the owner asks for of the music
	changes *change.Service // of the music; wireChanges makes it
	outside *outsideServices
	keys    *setup.Ring

	// One client each, so all share its pace.
	mb       *musicbrainz.Client
	covers   *coverart.Client
	songs    *lyrics.Client
	lastfm   *lastfm.Client   // nil without a key
	acoustID *acoustid.Client // nil without both keys
	shop     *audible.Client
}

func newBase(d *sql.DB, dir string, set settings.Settings, rules prepare.Rules) *base {
	mb := musicbrainz.New(set.MusicBrainz.URL, version)
	mb.PerSecond(int(set.MusicBrainz.PerSecond))

	keys := setup.NewRing(keyEnvs, os.Getenv, os.Getenv(secretEnv), repos.NewSecrets(d))
	return &base{db: d, dir: dir, set: set, keys: keys, folders: set.Folders(), rules: rules, queue: jobs.New(), outside: &outsideServices{},
		mb: mb, covers: coverart.New(nil, version), songs: newLyrics(d, set, nil), lastfm: newLastfm(keys), acoustID: newAcoustID(keys),
		shop: audible.New(nil)}
}

// newApp holds what of the program no topic makes.
func newApp(b *base) *app {
	return &app{
		set:      b.set,
		config:   b.dir,
		db:       b.db,
		backups:  filepath.Join(b.dir, backupDir),
		outside:  b.outside,
		source:   b.mb,
		queue:    b.queue,
		examples: jobs.New(),
		chores:   chores{hold: shortChore},
		rescans:  make(chan struct{}, 1),
		backedUp: make(chan struct{}, 1),
		again:    make(chan struct{}, 1),
		keys:     b.keys,
	}
}

// newSetup wires what changes the settings. Rules no start could read are
// refused there.
func (a *app) newSetup(b *base) *setup.Service {
	works := func(set settings.Settings) error {
		_, err := readRules(set)
		if err == nil {
			_, err = readBookRules(set)
		}
		return err
	}
	return setup.New(setup.Parts{Dir: b.dir, Store: repos.NewSecrets(b.db), Keys: b.keys, Works: works, Restart: func() { ring(a.again) }})
}

func open() (*app, error) {
	dir := configDir()
	set, rules, bookRules, err := readConfig(dir)
	if err != nil {
		return nil, err
	}
	d, err := db.Open(filepath.Join(dir, dbName))
	if err != nil {
		return nil, err
	}

	// By topic; the order counts.
	b := newBase(d, dir, set, rules)
	out := newApp(b)
	out.setup = out.newSetup(b)
	b.changes, out.libraries, out.refresh, out.history = wireChanges(b)
	out.changes = b.changes
	lib, in := out.wireMusic(b)
	out.books, out.originals, out.bookQueues, out.due = wireBooks(b, bookRules, out.libraries)
	lib.UseConfig(out.setup)
	useListening(lib, in, out.books)
	words := out.wirePageWork(b, lib)

	// serve restores the jobs. A run of lyrics needs its tasks before that,
	// as one of loudness needs the guard wireMusic has registered.
	out.albumCare.UseTasks(albumcare.ForWords, lyricsTasks(words))

	out.wireFinds(b)
	out.wireReports(d, dir, out.history) // last: it watches every queue
	return out, nil
}

func readRules(set settings.Settings) (prepare.Rules, error) {
	byPath, err := paths.New(set.Paths)
	if err != nil {
		return prepare.Rules{}, err
	}
	byTag, err := plan.NewTagRules(set.Tags)
	return prepare.Rules{Paths: byPath, Tags: byTag, Sure: set.Sure, Quiet: set.QuietFor, Again: set.SearchAgain, Tidy: set.Tidy, Target: set.LoudnessTarget, Names: set.ArtistLanguage, Prefer: set.PreferRelease, Books: booksOf(set)}, err
}

// pages wires what the server answers with: the services and the menu, which
// counts anew after each beat of pulse.
func (a *app) pages(pulse *repos.Pulse) http.Handler {
	a.library.UseJobs(a.examples, pulse.Beat)
	a.library.UseBeat(pulse.Beat)
	a.albumCare.UseJobs(a.examples, pulse.Beat)
	a.originals.UseBeat(pulse.Beat)
	counts := menu.New(pulse, menu.Sources{
		Inbox:  []menu.Counter{a.inbox.Waiting, a.books.Waiting},
		News:   []menu.Counter{a.artists.Fresh},
		Upkeep: []menu.Counter{a.library.Found},
		Books:  a.care.Found,
		Health: []menu.Counter{a.health.Warnings},
		Unsure: func() string { return a.inbox.Unsure() + a.books.Unsure() },
	})
	runs := web.Runs{Rescan: func() { ring(a.rescans) }, Queues: a.queues()}
	return web.Handler(web.Parts{
		Library: a.library, AlbumCare: a.albumCare, Books: a.books, Volumes: a.volumes, Care: a.care, Originals: a.originals, Inbox: a.inbox, History: a.history, Artists: a.artists,
		Fetch: a.fetch, Waiting: a.entries, Lyrics: a.lyrics, Auth: a.auth, Counts: counts, Health: a.health,
		Setup: a.setup, SignInKey: oidcSecretEnv, Supply: a.supply, Version: version, Finds: a.finds, Concerts: a.concerts, Trusted: a.set.Proxies(), Runs: runs, Chores: a.chores.list,
	})
}

// newServer is the web server of the program.
func newServer(address string, pages http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: pages, ReadHeaderTimeout: headerTimeout, IdleTimeout: idleTimeout}
}
