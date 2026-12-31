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

	"kontor/internal/checks"
	"kontor/internal/db"
	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/discogs"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/lyrics"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/auth"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/concerts"
	"kontor/internal/services/discover"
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
	"kontor/internal/services/volumes"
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

	ticketmasterKeyEnv = "KONTOR_TICKETMASTER_KEY"

	// notifyEnv is where messages go (B-04), an Apprise or webhook address.
	notifyEnv = "KONTOR_NOTIFY_URL"

	navidromeUserEnv     = "KONTOR_NAVIDROME_USER"
	navidromePasswordEnv = "KONTOR_NAVIDROME_PASSWORD"

	oidcSecretEnv = "KONTOR_OIDC_SECRET"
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
	// follows takes the owner's requests about those watched.
	follows *jobs.Queue
	bookQueues
	due      map[string]chan struct{} // has a library of them read again
	artists  *watch.Service
	finds    *discover.Service
	concerts *concerts.Service
	// concertAsks asks for concerts; it only reads, also while read-only.
	concertAsks *jobs.Queue
	volumes     *volumes.Service // of the series of audiobooks
	// volumeAsks asks Audible about series; it only reads, also while
	// read-only.
	volumeAsks *jobs.Queue
	// searches asks for suggestions; it only reads, also while read-only.
	searches *jobs.Queue
	entries  *waiting.Service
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

	// By topic. Each gets what it uses, so none can be wired too early.
	folders, queue, covers, outside := set.Folders(), jobs.New(), coverart.New(nil, version), &outsideServices{}
	mb := musicbrainz.New(set.MusicBrainz.URL, version)
	mb.PerSecond(int(set.MusicBrainz.PerSecond))
	changes, libraries, refresh, changeLog := wireChanges(d, dir, set, folders, queue)
	client, fm, ac := newLyrics(d, set, nil), newLastfm(), newAcoustID()
	prep, in := wireInbox(d, set, folders, rules, mb, changes, queue, client, fm, ac, covers, outside)
	words, sweeps := jobs.New(), jobs.New()
	supply, artists := wireArtists(d, dir, set, rules.Paths.Name, mb, changes, in, outside)
	entries := wireEntries(d, folders, mb, queue, outside)
	lib := wireLibrary(d, dir, folders, rules.Paths, changes, queue)
	lib.UseReleases(mb, set.ArtistLanguage, rules.Tags)
	lib.UseTags(set.Tags)
	runs, measures, follows := jobs.New(), jobs.New(), jobs.New()
	care := wireAlbumCare(d, lib, folders, rules.Paths, set.Tags, changes, queue, runs)
	lib.UseAnswers(repos.NewAnswers(d))
	artists.UseJobs(follows)
	useLoudness(care, set, rules.Tags, measures)
	useFingerprints(lib, care, set, ac, outside)
	audiobooks := audible.New(nil) // one, so all share its pace
	shelf, backup, queues, due := wireBooks(d, dir, set, bookRules, libraries, mb, audiobooks)
	useListening(lib, in, shelf)

	out := &app{
		libraries:    libraries,
		chores:       chores{hold: shortChore},
		pictureLooks: wirePictures(d, lib, set, covers),
		trashLooks:   countTrash(changeLog),

		set:        set,
		config:     dir,
		db:         d,
		backups:    filepath.Join(dir, backupDir),
		changes:    changes,
		inbox:      in,
		prep:       prep,
		library:    lib,
		albumCare:  care,
		books:      shelf,
		care:       bookcare.New(shelf, backup),
		originals:  backup,
		history:    changeLog,
		fetch:      supply,
		queue:      queue,
		lyrics:     wireLyrics(d, set, folders, client, changes, words, sweeps, outside),
		words:      words,
		sweeps:     sweeps,
		examples:   jobs.New(),
		rescans:    make(chan struct{}, 1),
		backedUp:   make(chan struct{}, 1),
		runs:       runs,
		measures:   measures,
		follows:    follows,
		bookQueues: queues,
		due:        due,
		artists:    artists,
		entries:    entries,
		auth:       newAuth(d, set.OIDC),
		outside:    outside,
		refresh:    refresh,
		source:     mb,
	}
	// Before the jobs are restored: a run of lyrics needs it to come back.
	care.UseTasks(albumcare.ForWords, lyricsTasks(out.lyrics))
	out.wireDiscover(d, mb, covers.DeezerPace(), fm)
	out.wireConcerts(d, mb)
	out.wireVolumes(d, audiobooks) // before the reports, which watch every queue
	out.wireReports(d, dir, changeLog)
	return out, nil
}

// judge is what checks knows about a replacement (Z-12).
var judge = prepare.Judge{Measurable: checks.MayBeFaked, Shortfalls: checks.Shortfalls}

// wireInbox wires what takes in albums, with what the settings ask of it.
func wireInbox(d *sql.DB, set settings.Settings, folders files.Folders, rules prepare.Rules, mb *musicbrainz.Client, changes *change.Service, queue *jobs.Queue, client *lyrics.Client, fm *lastfm.Client, ac *acoustid.Client, covers *coverart.Client, outside *outsideServices) (*prepare.Planner, *inbox.Service) {
	var words prepare.Lyrics
	if set.Lyrics {
		words = songsOf(client, set)
	}
	albums := repos.NewAlbums(d)
	prep := prepare.New(folders, mb, words, changes, albums, rules)
	useGenres(prep, set, fm, outside)
	prep.UseArchive(covers, coverart.ErrPicture)
	prep.Remember(repos.NewAnswers(d), set.AnswersFor, set.MissesFor)
	useSound(prep, set)
	useFingerprint(prep, set, ac, outside)
	prep.UseJudge(judge)
	// Without ffmpeg a replacement says that nobody measured it (Z-12).
	if spectrum, err := ffmpeg.New(ffmpeg.Program); err == nil {
		prep.UseSpectrum(spectrum)
	}
	return prep, inbox.New(prep, folders, changes, repos.NewMatches(d), albums, rules, queue)
}

// wireArtists wires the watched artists and the plugins that get their albums.
func wireArtists(d *sql.DB, dir string, set settings.Settings, name fetch.Namer, mb *musicbrainz.Client, changes *change.Service, in *inbox.Service, outside *outsideServices) (*fetch.Service, *watch.Service) {
	supply := newFetch(d, dir, set, changes, name)
	artists := newWatch(d, mb, in, supply, outside)
	// An address without a login is shown on health, not left out.
	switch client := newNavidrome(set); {
	case client != nil:
		artists.UseFavourites(client)
		outside.use(model.ServiceNavidrome, set.Navidrome)
	case set.Navidrome != "":
		outside.useWrong(model.ServiceNavidrome)
	}
	return supply, artists
}

// wireEntries wires the entries the owner makes for what no release fits.
func wireEntries(d *sql.DB, folders files.Folders, mb *musicbrainz.Client, queue *jobs.Queue, outside *outsideServices) *waiting.Service {
	entries := waiting.New(folders, repos.NewDrafts(d), repos.NewMatches(d), mb, queue)
	if token := os.Getenv(discogsEnv); token != "" {
		entries.UseDiscogs(discogs.New(nil, token))
		outside.use(model.ServiceDiscogs, "")
	}
	return entries
}

// wireLibrary wires the catalogue of the music.
func wireLibrary(d *sql.DB, dir string, folders files.Folders, rules *paths.Rules, changes *change.Service, queue *jobs.Queue) *library.Service {
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules)
	lib.UseConfig(dir)
	lib.UseChanges(changes, queue)
	changes.OnApplied(lib.Changed)
	return lib
}

// wireAlbumCare wires what changes many albums at once, with the guard of
// their loudness: before any job is restored.
func wireAlbumCare(d *sql.DB, lib *library.Service, folders files.Folders, rules *paths.Rules, tags settings.Tags, changes *change.Service, queue, runs *jobs.Queue) *albumcare.Service {
	care := albumcare.New(lib, repos.NewAlbums(d), folders, rules)
	care.UseTags(tags)
	care.UseChanges(changes, queue)
	care.UseRuns(repos.NewChanges(d), runs)
	return care
}

// countTrash returns the queue that looks what lies in the trashes.
func countTrash(changeLog *history.Service) *jobs.Queue {
	looks := jobs.New()
	changeLog.UseCounts(looks)
	return looks
}

// wirePictures lets the owner choose covers and artist pictures, and returns
// the queue of the searches.
func wirePictures(d *sql.DB, lib *library.Service, set settings.Settings, covers *coverart.Client) *jobs.Queue {
	looks := jobs.New()
	lib.UsePictures(library.Pictures{
		Offers: repos.NewOffers(d), Answers: repos.NewAnswers(d), Sources: covers, Looks: looks,
		AnswersFor: set.AnswersFor, MissesFor: set.MissesFor, Tidy: set.Tidy,
	})
	return looks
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
		Version: version, Finds: a.finds, Trusted: a.set.Proxies(), Runs: runs, Chores: a.chores.list,
	})
}

// newServer is the web server of the program.
func newServer(address string, pages http.Handler) *http.Server {
	return &http.Server{Addr: address, Handler: pages, ReadHeaderTimeout: headerTimeout, IdleTimeout: idleTimeout}
}
