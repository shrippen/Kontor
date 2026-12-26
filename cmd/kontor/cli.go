package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"kontor/internal/db"
	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/discogs"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/drivers/lastfm"
	"kontor/internal/drivers/lyrics"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/drivers/rsync"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/match"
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
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
	"kontor/internal/settings"

	"golang.org/x/term"
)

const (
	dbName    = "kontor.db"
	backupDir = "backups"
	listLimit = 50

	replaceFlag = "--replace"
	joinFlag    = "--join"

	lastfmKeyEnv    = "KONTOR_LASTFM_KEY"
	acoustidKeyEnv  = "KONTOR_ACOUSTID_KEY"
	acoustidUserEnv = "KONTOR_ACOUSTID_USER_KEY"
	discogsEnv      = "KONTOR_DISCOGS_TOKEN"
)

// previewFlags are what preview may do with the album that is there.
var previewFlags = map[string]inbox.PreviewMode{replaceFlag: inbox.PreviewReplace, joinFlag: inbox.PreviewJoin}

const usage = `usage:
  kontor serve                       run the server
  kontor healthcheck                 exit 0 if the server answers
  kontor version
  kontor search <folder>             find the releases an inbox folder may be
  kontor preview [--replace|--join] <folder> [release]
                                     plan the import of an inbox folder, as a
                                     MusicBrainz release (ID or address) or
                                     with its own tags; --replace also puts the
                                     album the page "Inbox" names as already in
                                     the library in the trash, in the same
                                     change: the folder must be searched by the
                                     running server first, no release means the
                                     one the page names, another is refused;
                                     --join instead copies only the tracks
                                     that album lacks into its folder
  kontor show <change>               list the steps of a change
  kontor apply <change>              carry out a planned change
  kontor undo <change>               take an applied change back
  kontor retry <change>              go on taking back a stuck change
  kontor changes                     list the latest changes
  kontor adopt [library]             this is the library: one of "libraries" in
                                     kontor.yaml by its name, without a name the
                                     music; once for an empty one, always once
                                     for one with a name, also after it got a
                                     new one, or if its file .kontor-library is
                                     gone
  kontor scan                        read what is new in the library and in
                                     those of "libraries"
  kontor beets <library.db>          take over what only beets knows, and
                                     list where it differs from the files
  kontor password                    set the password for the pages; signs
                                     everyone out`

var errUsage = errors.New(usage)

// app is everything wired together.
type app struct {
	// libraries has the services of all libraries; changes is that of the music.
	libraries change.Libraries

	set     settings.Settings
	db      *sql.DB
	backups string
	changes *change.Service
	inbox   *inbox.Service
	library *library.Service
	books   *books.Service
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

	mode := apply.Writable
	if set.ReadOnly {
		mode = apply.ReadOnly
	}
	folders := set.Folders()
	log, queue := repos.NewChanges(d), jobs.New()
	writer := newWriter(folders, mode)
	writer.KeepLanes(booksOf(set))
	changes := change.New(log, repos.NewMark(d), writer, folders)
	refresh := newRefresh(set)
	if refresh != nil {
		changes.OnApplied(refresh.Changed)
	}
	libraries, queues := newLibraries(d, dir, set, mode, changes), newBookQueues()
	mb := musicbrainz.New(musicbrainz.DefaultURL, version)
	var words inbox.Lyrics
	if set.Lyrics {
		words = lyrics.New(nil)
	}
	in := inbox.New(folders, mb, words, changes, repos.NewMatches(d), repos.NewAlbums(d), rules, queue)
	useGenres(in, set)
	in.Remember(repos.NewAnswers(d), set.AnswersFor, set.MissesFor)
	useSound(in, set)
	useFingerprint(in, set)
	supply := newFetch(d, dir, set, changes, rules.Paths.Name)
	artists := newWatch(d, mb, in, supply)
	if client := newNavidrome(set); client != nil {
		artists.UseFavourites(client)
	}
	entries := waiting.New(folders, repos.NewDrafts(d), repos.NewMatches(d), mb, queue)
	if token := os.Getenv(discogsEnv); token != "" {
		entries.UseDiscogs(discogs.New(nil, token))
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules.Paths)
	lib.UseConfig(dir)
	lib.UseChanges(changes, queue)
	return &app{
		libraries: libraries,

		set:        set,
		db:         d,
		backups:    filepath.Join(dir, backupDir),
		changes:    changes,
		inbox:      in,
		library:    lib,
		books:      newBooks(d, dir, set, bookRules, libraries, queues, mb),
		history:    history.New(libraries, log, queue),
		fetch:      supply,
		queue:      queue,
		examples:   jobs.New(),
		bookQueues: queues,
		due:        followBooks(libraries),
		artists:    artists,
		entries:    entries,
		auth:       auth.New(repos.NewAuth(d)),
		refresh:    refresh,
		source:     mb,
	}, nil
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

// useSound has the inbox find loudness, tempo and key, as far as the settings
// ask for them and the programs are there.
func useSound(in *inbox.Service, set settings.Settings) {
	if !set.Loudness && !set.Tempo && !set.Key {
		return
	}
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("importing without loudness, tempo and key", "err", err)
		return
	}
	if set.Loudness {
		in.UseMeter(meter)
	}
	if set.Tempo {
		in.UseTempo(meter)
	}
	if !set.Key {
		return
	}
	finder, err := keyfinder.New(keyfinder.Program, meter)
	if err != nil {
		slog.Warn("importing without the key", "err", err)
		return
	}
	in.UseKeys(finder)
}

// useGenres has the inbox ask Last.fm for genres, as far as the settings ask
// for them and there is a key.
func useGenres(in *inbox.Service, set settings.Settings) {
	if !set.Genres {
		return
	}
	key := os.Getenv(lastfmKeyEnv)
	if key == "" {
		slog.Info("importing without genres: " + lastfmKeyEnv + " is not set")
		return
	}
	in.UseGenres(lastfm.New(nil, key))
}

// useFingerprint has the inbox ask AcoustID by the sound of the files, as far
// as the settings ask for it and there are both keys and fpcalc.
func useFingerprint(in *inbox.Service, set settings.Settings) {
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
	in.UseFingerprint(printer, acoustid.New(nil, key, user))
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

func readRules(set settings.Settings) (inbox.Rules, error) {
	byPath, err := paths.New(set.Paths)
	if err != nil {
		return inbox.Rules{}, err
	}
	byTag, err := plan.NewTagRules(set.Tags)
	return inbox.Rules{Paths: byPath, Tags: byTag, Sure: set.Sure, Quiet: set.QuietFor, Again: set.SearchAgain, Tidy: set.Tidy, Target: set.LoudnessTarget, Names: set.ArtistLanguage, Books: booksOf(set)}, err
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "healthcheck":
		// Docker asks every few seconds: leave the database alone.
		set, err := settings.Load(configDir())
		if err != nil {
			return err
		}
		return healthy(ctx, set.Listen)
	}

	a, err := open()
	if err != nil {
		return err
	}
	defer a.db.Close()

	err = a.do(ctx, out, args[0], args[1:])
	// A failed command may still have finished an interrupted change. The
	// server tells by itself.
	if args[0] != "serve" {
		a.tellNow(ctx)
	}
	return err
}

// do runs a command that needs the database.
func (a *app) do(ctx context.Context, out io.Writer, command string, args []string) error {
	mode := inbox.PreviewAdd
	if command == "preview" && len(args) > 0 {
		if flagged, ok := previewFlags[args[0]]; ok {
			mode, args = flagged, args[1:]
		}
	}

	switch len(args) {
	case 0:
		return a.plain(ctx, out, command)
	case 1:
		switch command {
		case "preview":
			return a.preview(ctx, out, args[0], "", mode)
		case "search":
			return a.search(ctx, out, args[0])
		case "beets":
			return a.beets(out, args[0])
		case "adopt":
			return a.adopt(args[0])
		}
		return a.onChange(out, command, args[0])
	}
	if command == "preview" && len(args) == 2 {
		return a.preview(ctx, out, args[0], args[1], mode)
	}
	return errUsage
}

// plain handles the commands without arguments.
func (a *app) plain(ctx context.Context, out io.Writer, command string) error {
	switch command {
	case "serve":
		return a.serve(ctx)
	case "changes":
		return a.list(out)
	case "adopt":
		return a.adopt(model.MusicLibrary)
	case "password":
		return a.password(out)
	case "scan":
		return a.scanAll(ctx, out)
	}
	return errUsage
}

// adopt makes the folder of a library the one Kontor knows.
func (a *app) adopt(name string) error {
	if a.libraries[name] == nil {
		return fmt.Errorf("%s names no library %q", settings.FileName, name)
	}
	return a.libraries.Adopt(name)
}

// onChange handles the commands that name a change by its number.
func (a *app) onChange(out io.Writer, command, number string) error {
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return errUsage
	}

	if !slices.Contains([]string{"show", "apply", "retry", "undo"}, command) {
		return errUsage
	}
	found, err := a.changes.Get(id)
	if err != nil {
		return err
	}
	if command == "show" {
		printChange(out, found)
		return nil
	}

	service, err := a.libraries.Of(found)
	if err != nil {
		return err
	}
	switch command {
	case "apply":
		if err := service.Apply(id); err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d applied\n", id)
		return nil
	case "retry":
		if err := service.Retry(id); err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d taken back\n", id)
		return nil
	case "undo":
		reverse, err := service.Undo(id)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "change %d taken back by change %d\n", id, reverse.ID)
		return nil
	}
	return errUsage
}

func (a *app) preview(ctx context.Context, out io.Writer, folder, release string, mode inbox.PreviewMode) error {
	var found inbox.Preview
	var err error
	switch mode {
	case inbox.PreviewReplace:
		found, err = a.inbox.PreviewReplace(ctx, folder, release)
	case inbox.PreviewJoin:
		found, err = a.inbox.PreviewJoin(ctx, folder, release)
	default:
		found, err = a.inbox.Preview(ctx, folder, release, model.OriginOwner)
	}
	if err != nil {
		return err
	}
	printChange(out, found.Change)
	if found.Existing != "" {
		fmt.Fprintf(out, "already in the library: %s\n", oneLine(found.Existing))
	}
	for _, file := range found.Others {
		fmt.Fprintf(out, "stays behind: %s\n", oneLine(file.Name))
	}
	return nil
}

// search prints one release a line: ID, MusicBrainz' score, Kontor's
// match, name, what tells it apart.
func (a *app) search(ctx context.Context, out io.Writer, folder string) error {
	found, err := a.inbox.Search(ctx, folder)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		fmt.Fprintln(out, "no release found")
		return nil
	}
	for _, c := range found {
		match := fmt.Sprintf("%d %%", match.Percent(c.Match))
		if c.Unscored != "" {
			match = "–"
		}
		fmt.Fprintf(out, "%s\t%d\t%s\t%s – %s\t%s\n", oneLine(c.ReleaseID), c.Score, match, oneLine(c.Artist), oneLine(c.Title), oneLine(details(c)))
	}
	return nil
}

// details is e.g. "1994 DE CD, 11 tracks, Harbour Records FS-1".
func details(c model.Candidate) string {
	var first []string
	if c.Year > 0 {
		first = append(first, strconv.Itoa(c.Year))
	}
	for _, part := range []string{c.Country, c.Format} {
		if part != "" {
			first = append(first, part)
		}
	}
	out := strings.Join(first, " ") + fmt.Sprintf(", %d tracks", c.Tracks)
	if label := strings.TrimSpace(c.Label + " " + c.CatalogNumber); label != "" {
		out += ", " + label
	}
	if c.Unscored != "" {
		out += ", not scored: " + c.Unscored
	}
	return out
}

func (a *app) beets(out io.Writer, file string) error {
	differences, err := a.library.FromBeets(file)
	if err != nil {
		return err
	}
	for _, d := range differences {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", d.What, oneLine(d.Folder), oneLine(d.Beets), oneLine(d.Kontor))
	}
	return nil
}

func (a *app) list(out io.Writer) error {
	changes, err := a.changes.List(listLimit)
	if err != nil {
		return err
	}
	for _, c := range changes {
		fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s", c.ID, c.Created.Format("2006-01-02 15:04"), c.Kind, c.Told(), oneLine(c.Title))
		if c.Library != model.MusicLibrary {
			fmt.Fprintf(out, "\tlibrary %s", oneLine(c.Library))
		}
		fmt.Fprintln(out)
	}
	return nil
}

func printChange(out io.Writer, c model.Change) {
	fmt.Fprintf(out, "change %d: %s %q, %s\n", c.ID, c.Kind, c.Title, c.Told())
	if c.Library != model.MusicLibrary {
		fmt.Fprintf(out, "  library %s\n", oneLine(c.Library))
	}
	if c.Note != "" {
		fmt.Fprintf(out, "  %s\n", oneLine(c.Note))
	}
	if c.Moves() {
		from, to := c.Route()
		fmt.Fprintf(out, "  from folder %s\n    to %s\n", oneLine(from), oneLine(to))
	} else if c.Replaces != "" {
		fmt.Fprintf(out, "  replaces %s: its files go to the trash\n", oneLine(c.Replaces))
	}
	if len(c.Joins) > 0 {
		fmt.Fprintf(out, "  joins %s: only the lacking tracks, what is there stays\n", oneLine(c.Folder))
	}
	steps, originals := change.Originals(change.View(c))
	for _, step := range steps {
		if step.From == "" {
			fmt.Fprintf(out, "  %s %s\n", step.Kind, oneLine(step.To))
		} else {
			fmt.Fprintf(out, "  %s %s\n    to %s\n", step.Kind, oneLine(step.From), oneLine(step.To))
		}
		if step.DropsImages {
			fmt.Fprintln(out, "    - embedded pictures")
		}
		if step.KeepsImages {
			fmt.Fprintln(out, "    embedded pictures stay in the tracks")
		}
		for _, tag := range step.Tags {
			printTag(out, tag)
		}
	}
	if originals > 0 {
		fmt.Fprintf(out, "  the originals go to the trash (%d files)\n", originals)
	}
}

// printTag marks a new tag with "+", a removed one with "-" and a changed
// one with "~".
func printTag(out io.Writer, tag change.TagView) {
	name := oneLine(tag.Name)
	switch tag.Kind {
	case change.TagRemoved:
		fmt.Fprintf(out, "    - %s: %q\n", name, tag.Was)
	case change.TagNew:
		fmt.Fprintf(out, "    + %s: %q\n", name, tag.Will)
	default:
		fmt.Fprintf(out, "    ~ %s: %q becomes %q\n", name, tag.Was, tag.Will)
	}
}

// password asks for the new password twice. On a terminal it is not shown;
// piped in, it is the first two lines.
func (a *app) password(out io.Writer) error {
	read := readLine(bufio.NewReader(os.Stdin))
	fmt.Fprint(out, "New password: ")
	first, err := read()
	if err != nil {
		return err
	}
	fmt.Fprint(out, "\nOnce more: ")
	second, err := read()
	if err != nil {
		return err
	}
	fmt.Fprintln(out)
	if first != second {
		return errors.New("the two passwords differ")
	}
	if err := a.auth.SetPassword(first); err != nil {
		return err
	}
	fmt.Fprintln(out, "Password set.")
	return nil
}

// readLine reads a line without showing it, if stdin is a terminal.
func readLine(in *bufio.Reader) func() (string, error) {
	return func() (string, error) {
		fd := int(os.Stdin.Fd())
		if term.IsTerminal(fd) {
			line, err := term.ReadPassword(fd)
			return string(line), err
		}
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
}
