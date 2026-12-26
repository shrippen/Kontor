package main

// Here all parts are made and tied together, and here are the names of all
// environment variables.

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/discogs"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/lyrics"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/navidrome"
	"kontor/internal/drivers/notify"
	"kontor/internal/drivers/rsync"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/menu"
	"kontor/internal/services/prepare"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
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

	// notifyEnv is where messages go (B-04), an Apprise or webhook address.
	notifyEnv = "KONTOR_NOTIFY_URL"

	navidromeUserEnv     = "KONTOR_NAVIDROME_USER"
	navidromePasswordEnv = "KONTOR_NAVIDROME_PASSWORD"
)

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

	set     settings.Settings
	db      *sql.DB
	backups string
	changes *change.Service
	inbox   *inbox.Service
	prep    *prepare.Planner // plans the imports of the inbox
	library *library.Service
	books   *books.Service
	care    *books.Care // of the shelves of books
	history *history.Service
	fetch   *fetch.Service
	queue   *jobs.Queue
	// examples works out what the path rules show, also while read-only.
	examples *jobs.Queue
	bookQueues
	due     map[string]chan struct{} // has a library of them read again
	artists *watch.Service
	entries *waiting.Service
	auth    *auth.Service
	refresh *library.Refresh // nil: Navidrome is not told
	source  *musicbrainz.Client
	running sync.WaitGroup // what serve has started and waits for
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

func open() (*app, error) {
	dir := configDir()
	set, err := settings.Load(dir)
	if err != nil {
		return nil, err
	}
	rules, err := readRules(set)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", settings.FileName, err)
	}
	bookRules, err := readBookRules(set)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", settings.FileName, err)
	}
	d, err := db.Open(filepath.Join(dir, dbName))
	if err != nil {
		return nil, err
	}

	// By topic. Each gets what it uses, so none can be wired too early.
	folders, queue := set.Folders(), jobs.New()
	mb := musicbrainz.New(musicbrainz.DefaultURL, version)
	changes, libraries, refresh, changeLog := wireChanges(d, dir, set, folders, queue)
	prep, in := wireInbox(d, set, folders, rules, mb, changes, queue)
	supply, artists := wireArtists(d, dir, set, rules.Paths.Name, mb, changes, in)
	entries := wireEntries(d, folders, mb, queue)
	lib := wireLibrary(d, dir, folders, rules.Paths, changes, queue)
	shelf, queues, due := wireBooks(d, dir, set, bookRules, libraries, mb)

	return &app{
		libraries: libraries,

		set:        set,
		db:         d,
		backups:    filepath.Join(dir, backupDir),
		changes:    changes,
		inbox:      in,
		prep:       prep,
		library:    lib,
		books:      shelf,
		care:       books.NewCare(shelf),
		history:    changeLog,
		fetch:      supply,
		queue:      queue,
		examples:   jobs.New(),
		bookQueues: queues,
		due:        due,
		artists:    artists,
		entries:    entries,
		auth:       auth.New(repos.NewAuth(d)),
		refresh:    refresh,
		source:     mb,
	}, nil
}

// wireChanges wires what alters the files of all libraries, and its history.
// The first service is that of the music.
func wireChanges(d *sql.DB, dir string, set settings.Settings, folders files.Folders, queue *jobs.Queue) (*change.Service, change.Libraries, *library.Refresh, *history.Service) {
	mode := apply.Writable
	if set.ReadOnly {
		mode = apply.ReadOnly
	}
	writer := newWriter(folders, mode)
	writer.KeepLanes(booksOf(set))
	log := repos.NewChanges(d)
	changes := change.New(log, repos.NewMark(d), writer, folders)

	refresh := newRefresh(set)
	if refresh != nil {
		changes.OnApplied(refresh.Changed)
	}
	libraries := newLibraries(d, dir, set, mode, changes)
	return changes, libraries, refresh, history.New(libraries, log, queue)
}

// wireInbox wires what takes in albums, with what the settings ask of it.
func wireInbox(d *sql.DB, set settings.Settings, folders files.Folders, rules prepare.Rules, mb *musicbrainz.Client, changes *change.Service, queue *jobs.Queue) (*prepare.Planner, *inbox.Service) {
	var words prepare.Lyrics
	if set.Lyrics {
		words = lyrics.New(nil)
	}
	albums := repos.NewAlbums(d)
	prep := prepare.New(folders, mb, words, changes, albums, rules)
	useGenres(prep, set)
	prep.Remember(repos.NewAnswers(d), set.AnswersFor, set.MissesFor)
	useSound(prep, set)
	useFingerprint(prep, set)
	return prep, inbox.New(prep, folders, changes, repos.NewMatches(d), albums, rules, queue)
}

// wireArtists wires the watched artists and the plugins that get their albums.
func wireArtists(d *sql.DB, dir string, set settings.Settings, name fetch.Namer, mb *musicbrainz.Client, changes *change.Service, in *inbox.Service) (*fetch.Service, *watch.Service) {
	supply := newFetch(d, dir, set, changes, name)
	artists := newWatch(d, mb, in, supply)
	if client := newNavidrome(set); client != nil {
		artists.UseFavourites(client)
	}
	return supply, artists
}

// wireEntries wires the entries the owner makes for what no release fits.
func wireEntries(d *sql.DB, folders files.Folders, mb *musicbrainz.Client, queue *jobs.Queue) *waiting.Service {
	entries := waiting.New(folders, repos.NewDrafts(d), repos.NewMatches(d), mb, queue)
	if token := os.Getenv(discogsEnv); token != "" {
		entries.UseDiscogs(discogs.New(nil, token))
	}
	return entries
}

// wireLibrary wires the catalogue of the music.
func wireLibrary(d *sql.DB, dir string, folders files.Folders, rules *paths.Rules, changes *change.Service, queue *jobs.Queue) *library.Service {
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules)
	lib.UseConfig(dir)
	lib.UseChanges(changes, queue)
	return lib
}

// wireBooks wires the audiobooks: their service, queues and rescans.
func wireBooks(d *sql.DB, dir string, set settings.Settings, rules map[string]*paths.Rules, libraries change.Libraries, mb *musicbrainz.Client) (*books.Service, bookQueues, map[string]chan struct{}) {
	queues := newBookQueues()
	shelf := newBooks(d, dir, set, rules, libraries, queues, mb)
	due := followBooks(libraries)
	// The check of the originals orders the scan a change has not rung for.
	shelf.UseRescan(func(library string) { ring(due[library]) })
	return shelf, queues, due
}

// newLibraries wires a service for each library besides the music; all lock in
// the trash of the music, as they share its inbox. It touches no folder: one
// that is not there fails only what is asked of it.
func newLibraries(d *sql.DB, dir string, set settings.Settings, mode apply.Mode, music *change.Service) change.Libraries {
	out := change.Libraries{model.MusicLibrary: music}
	for _, library := range set.Libraries {
		folders := bookFolders(dir, set, library)
		writer := newWriter(folders, mode)
		writer.LockIn(set.Folders()[model.RootTrash])
		writer.DropTwins()
		writer.KeepLanes(booksOf(set))
		changes := change.New(repos.NewChanges(d).Of(library.Name), repos.NewMark(d).Of(library.Name), writer, folders)
		changes.Require(music)
		out[library.Name] = changes
	}
	return out
}

// newWriter wires what writes in the music folders; without rsync it refuses
// to move files between file systems.
func newWriter(folders files.Folders, mode apply.Mode) *apply.Writer {
	writer := apply.New(folders, mode)
	copier, err := rsync.New(rsync.Program)
	if err != nil {
		slog.Debug("files stay on their file system", "err", err)
		return writer
	}
	// A stop of the program must not turn a change around: as after any
	// crash, the next start finishes it.
	writer.UseCopy(func(from, to string) error { return copier.Copy(context.Background(), from, to) })
	return writer
}

// newFetch wires the service that gets albums through plugins.
func newFetch(d *sql.DB, dir string, set settings.Settings, changes *change.Service, name fetch.Namer) *fetch.Service {
	mode := fetch.Fetching
	if set.ReadOnly {
		mode = fetch.ReadOnly
	}
	// The plugins get absolute folders: they work in their own.
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return fetch.New(fetch.Parts{
		Downloads: repos.NewDownloads(d), Plugins: repos.NewPlugins(d), Albums: repos.NewAlbums(d), Matches: repos.NewMatches(d),
		Changes: changes, Inbox: set.Folders(), Name: name, Dir: filepath.Join(abs, pluginDir), Staging: filepath.Join(abs, stagingDir),
		Secret: os.Getenv(secretEnv), Mode: mode, Keep: ownFolders(abs, set),
	})
}

// ownFolders are those of Kontor and its libraries, closed to plugins.
func ownFolders(dir string, set settings.Settings) []string {
	out := []string{dir}
	add := func(folders files.Folders) {
		for _, folder := range folders {
			out = append(out, folder)
		}
	}

	add(set.Folders())
	for _, library := range set.Libraries {
		add(bookFolders(dir, set, library))
	}
	return out
}

// useSound has the planner find loudness, tempo and key, as far as the settings
// ask for them and the programs are there.
func useSound(prep *prepare.Planner, set settings.Settings) {
	if !set.Loudness && !set.Tempo && !set.Key {
		return
	}
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("importing without loudness, tempo and key", "err", err)
		return
	}
	if set.Loudness {
		prep.UseMeter(meter)
	}
	if set.Tempo {
		prep.UseTempo(meter)
	}
	if !set.Key {
		return
	}
	finder, err := keyfinder.New(keyfinder.Program, meter)
	if err != nil {
		slog.Warn("importing without the key", "err", err)
		return
	}
	prep.UseKeys(finder)
}

// useGenres has the planner ask Last.fm for genres, as far as the settings ask
// for them and there is a key.
func useGenres(prep *prepare.Planner, set settings.Settings) {
	if !set.Genres {
		return
	}
	key := os.Getenv(lastfmKeyEnv)
	if key == "" {
		slog.Info("importing without genres: " + lastfmKeyEnv + " is not set")
		return
	}
	prep.UseGenres(lastfm.New(nil, key))
}

// useFingerprint has the planner ask AcoustID by the sound of the files, as far
// as the settings ask for it and there are both keys and fpcalc.
func useFingerprint(prep *prepare.Planner, set settings.Settings) {
	if !set.Fingerprint {
		return
	}
	key, user := os.Getenv(acoustidKeyEnv), os.Getenv(acoustidUserEnv)
	if key == "" || user == "" {
		slog.Info("searching without fingerprints: " + acoustidKeyEnv + " and " + acoustidUserEnv + " are not both set")
		return
	}
	printer, err := fpcalc.New(fpcalc.Program)
	if err != nil {
		slog.Warn("searching without fingerprints", "err", err)
		return
	}
	prep.UseFingerprint(printer, acoustid.New(nil, key, user))
}

// newWatch watches artists and sends the messages, also about what the inbox
// found. Its run (artists.Run) asks every artist once a day, also while
// read-only: it changes no music.
func newWatch(d *sql.DB, mb *musicbrainz.Client, in *inbox.Service, getter watch.Getter) *watch.Service {
	var sender watch.Sender
	if address := os.Getenv(notifyEnv); address != "" {
		client, err := notify.New(address, nil)
		if err != nil {
			slog.Warn("no messages are sent", "variable", notifyEnv, "err", err)
		} else {
			sender = client
		}
	}
	artists := watch.New(repos.NewWatched(d), repos.NewAlbums(d), mb, sender, getter)
	if sender != nil {
		in.OnHit(artists.Report)
	}
	return artists
}

// newRefresh tells Navidrome about changes (A-07), or is nil: no address,
// no login, or read-only, where nothing changes.
func newRefresh(set settings.Settings) *library.Refresh {
	client := newNavidrome(set)
	if set.ReadOnly || client == nil {
		return nil
	}
	return library.NewRefresh(client)
}

// newNavidrome is nil without an address or a login.
func newNavidrome(set settings.Settings) *navidrome.Client {
	user, password := os.Getenv(navidromeUserEnv), os.Getenv(navidromePasswordEnv)
	if set.Navidrome == "" || user == "" || password == "" {
		return nil
	}
	return navidrome.New(set.Navidrome, user, password, set.NavidromeLibrary)
}

// newBooks wires what reads the libraries of audiobooks. It touches no folder.
func newBooks(d *sql.DB, dir string, set settings.Settings, rules map[string]*paths.Rules, changes change.Libraries, queues bookQueues, mb books.MusicBrainz) *books.Service {
	var libraries []books.Library
	for _, library := range set.Libraries {
		libraries = append(libraries, books.Library{Name: library.Name, Folders: bookFolders(dir, set, library),
			Books: repos.NewBooks(d, library.Name), Marks: repos.NewMark(d).Of(library.Name),
			Inbox: library.Inbox(), Paths: rules[library.Name], Changes: changes[library.Name], Shop: library.Shop()})
	}
	out := books.New(libraries)
	if set.Backup != "" && len(libraries) > 0 {
		out.UseOriginals(repos.NewOriginals(d), libraries[0].Folders) // all have the same
	}
	in := books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: queues.joins, Fixes: queues.fixes, Looks: queues.looks, Quiet: set.QuietFor,
		Asks: queues.asks, Audible: audible.New(nil), Covers: coverart.New(nil, version), Audnexus: audnexus.New(nil), MusicBrainz: mb}
	if len(libraries) > 0 {
		var decoder books.Decoder // none: backup is read, nothing checked
		program, err := ffmpeg.New(ffmpeg.Program)
		if err != nil {
			slog.Warn("reading audiobooks without their chapters, and joining none", "err", err)
		} else {
			out.UseChapters(program)
			decoder, in.Joiner = program, program
		}
		out.UseDecoder(decoder, queues.checks)
	}
	out.UseInbox(in)
	return out
}

// bookFolders are the folders of a library of audiobooks, with the one its
// m4b files are joined in and that of the originals, if there is one.
func bookFolders(dir string, set settings.Settings, library settings.Library) files.Folders {
	folders := files.Folders(set.FoldersOf(library))
	folders[model.RootWork] = filepath.Join(dir, workDir)
	if set.Backup != "" {
		folders[model.RootBackup] = filepath.Clean(set.Backup)
	}
	return folders
}

// booksOf are the folders of the inbox for audiobooks.
func booksOf(set settings.Settings) []string {
	var out []string
	for _, library := range set.Libraries {
		out = append(out, library.Inbox())
	}
	return out
}

// followBooks has a library of audiobooks read again after each of its
// changes: a book that came in or was taken back is on the shelf at once.
func followBooks(libraries change.Libraries) map[string]chan struct{} {
	out := map[string]chan struct{}{}
	for name, changes := range libraries {
		if name == model.MusicLibrary {
			continue
		}
		wake := make(chan struct{}, 1)
		out[name] = wake
		changes.OnApplied(func([]string) { ring(wake) })
	}
	return out
}

// readBookRules reads the rules of each library of audiobooks, by its name.
func readBookRules(set settings.Settings) (map[string]*paths.Rules, error) {
	out := map[string]*paths.Rules{}
	for _, library := range set.Libraries {
		rules, err := paths.NewBooks(library.Paths)
		if err != nil {
			return nil, fmt.Errorf("library %q: %w", library.Name, err)
		}
		out[library.Name] = rules
	}
	return out, nil
}

func readRules(set settings.Settings) (prepare.Rules, error) {
	byPath, err := paths.New(set.Paths)
	if err != nil {
		return prepare.Rules{}, err
	}
	byTag, err := plan.NewTagRules(set.Tags)
	return prepare.Rules{Paths: byPath, Tags: byTag, Sure: set.Sure, Quiet: set.QuietFor, Again: set.SearchAgain, Tidy: set.Tidy, Target: set.LoudnessTarget, Names: set.ArtistLanguage, Books: booksOf(set)}, err
}

// pages wires what the server answers with: the services and the menu, which
// counts anew after each beat of pulse.
func (a *app) pages(pulse *repos.Pulse) http.Handler {
	a.library.UseJobs(a.examples, pulse.Beat)
	a.books.UseBeat(pulse.Beat)
	counts := menu.New(pulse, menu.Sources{
		Inbox:  []menu.Counter{a.inbox.Waiting, a.books.Waiting},
		News:   []menu.Counter{a.artists.Fresh},
		Upkeep: []menu.Counter{a.library.Found},
		Books:  a.care.Found,
		Unsure: func() string { return a.inbox.Unsure() + a.books.Unsure() },
	})
	return web.Handler(a.library, a.books, a.care, a.inbox, a.history, a.artists, a.fetch, a.entries, a.auth, counts, a.set.Proxies())
}

// newServer is the web server of the program.
func newServer(address string, pages http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: pages, ReadHeaderTimeout: headerTimeout, IdleTimeout: idleTimeout}
}
