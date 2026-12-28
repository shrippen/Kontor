// Package library keeps the catalogue in step with the music files.
package library

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"kontor/internal/checks"
	"kontor/internal/drivers/beets"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
)

// ErrNoScan means the catalogue is empty: beets' folders could not be
// matched to the disk's spelling.
var ErrNoScan = errors.New("the catalogue is empty; run kontor scan first")

// ErrNotLibrary means the folder lacks the mark Kontor gave its library:
// another disk, or one not mounted, in its place.
var ErrNotLibrary = errors.New("this is not the library Kontor knows: is it mounted? If its file .kontor-library is gone, run kontor adopt (with read_only: false, as it writes that file)")

// ErrEmpty means a library that had albums has none now.
var ErrEmpty = errors.New("no music in the library; is it mounted?")

// batch is how many albums go into one transaction.
const batch = 100

// Service reads the library. It changes a music file only through
// services/change, once the owner has seen the preview (edit.go).
type Service struct {
	taskers  taskers // see UseTasks
	albums   *repos.Albums
	marks    *repos.Mark
	folders  files.Folders
	rules    *paths.Rules
	config   string // the folder of kontor.yaml; "": its rules cannot be saved
	progress progress
	edits    edits
	wanting  wanting
	proposed proposed
	loud     loud                            // recomputing loudness (Z-04)
	printer  Printer                         // nil: no fingerprints for doubles (Z-06)
	spectrum Spectrum                        // nil: no highs are measured (Z-10)
	rated    func(path string) (bool, error) // nil: ratings in MP3 are not seen
	sound    sound                           // checking tags against it (#290)
	shown    remembered                      // the example of the path rules
	source   source                          // what albums are compared with
	tags     settings.Tags
	many     *many          // nil: no runs over many albums
	answers  *repos.Answers // nil: no English names for spellings
	pictures Pictures       // see UsePictures
	player   Converting     // nil: nothing is converted to be listened to
}

// New returns the service; rules say where an album belongs.
func New(albums *repos.Albums, marks *repos.Mark, folders files.Folders, rules *paths.Rules) *Service {
	return &Service{albums: albums, marks: marks, folders: folders, rules: rules}
}

// Result counts what a scan did.
type Result struct {
	Albums int // in the library now
	Read   int // new or changed
	Gone   int
}

// Scan reads every album that is new, has changed since the last time or
// could not be read then.
// Stopped halfway, the next scan goes on from there.
func (s *Service) Scan(ctx context.Context) (Result, error) {
	return s.ScanWithin(ctx, func(scan func() error) error { return scan() })
}

// ScanWithin is Scan run inside within, which may refuse it, e.g. while it
// cannot take a lock; the pages learn why from Progress all the same.
func (s *Service) ScanWithin(ctx context.Context, within func(scan func() error) error) (Result, error) {
	return s.read(ctx, within, model.ReadChanged)
}

// Rebuild is ScanWithin that reads every album anew, so that nothing of the
// catalogue is taken on trust (A-04). Each album is replaced in one step:
// broken off, the catalogue still holds all of them, and a further call ends
// the work. What it keeps of a shut folder stays.
func (s *Service) Rebuild(ctx context.Context, within func(scan func() error) error) (Result, error) {
	return s.read(ctx, within, model.ReadAll)
}

func (s *Service) read(ctx context.Context, within func(scan func() error) error, mode model.Reading) (Result, error) {
	s.progress.start()
	var result Result
	err := within(func() error {
		var err error
		result, err = s.scan(ctx, mode)
		return err
	})
	s.progress.end(result, err)
	return result, err
}

func (s *Service) scan(ctx context.Context, mode model.Reading) (Result, error) {
	if err := s.identify(); err != nil {
		return Result{}, err
	}
	now, bare, err := scan.List(ctx, s.folders, model.RootLibrary)
	shut, err := scan.Open(err)
	if err != nil {
		return Result{}, err
	}
	before, err := s.albums.Files()
	if err != nil {
		return Result{}, err
	}

	kept, gone := unseen(before, now, shut)
	if len(now) == 0 && len(gone) > 0 {
		return Result{}, ErrEmpty
	}
	if err := s.keepShut(shut); err != nil {
		return Result{}, err
	}

	again, err := s.again()
	if err != nil {
		return Result{}, err
	}

	changed, same := toRead(now, before, again, mode)
	slices.Sort(changed)
	if slices.ContainsFunc(changed, func(folder string) bool { return before[folder] == nil }) {
		s.progress.lack() // until the scan ends well
	}
	s.progress.reading(0, len(changed))

	result := Result{Albums: len(now) + len(kept), Read: len(changed), Gone: len(gone)}
	if err := s.readAll(ctx, changed, now, same); err != nil {
		return result, err
	}
	if err := s.albums.Drop(gone); err != nil {
		return result, err
	}
	if err := s.albums.FollowKept(); err != nil {
		return result, err
	}
	maps.Copy(now, kept)
	return result, s.proposals(now, bare, shut)
}

// toRead names the folders to read: all for ReadAll, else the changed ones and
// those of again. same are the ones whose files are as before, but for a mark
// to read them again.
func toRead(now, before map[string][]model.File, again map[string]bool, mode model.Reading) (folders []string, same map[string]bool) {
	same = map[string]bool{}
	for folder, list := range now {
		unchanged := scan.Same(before[folder], list)
		if unchanged || scan.SameButMarked(before[folder], list) {
			same[folder] = true
		}
		if mode == model.ReadAll || again[folder] || !unchanged {
			folders = append(folders, folder)
		}
	}
	return folders, same
}

// proposals stores what the maintenance pages show and propose beyond each album's
// own files: the folder the rules want, the folders without music, the
// lyrics left in them, and the albums' plain lyrics.
func (s *Service) proposals(albums, bare map[string][]model.File, shut model.Shut) error {
	if err := s.wantAnew(); err != nil {
		return err
	}
	if err := s.albums.SetTree(bare, append(checks.Unread(bare), shut...), checks.Foreign(scan.Music, albums, bare)); err != nil {
		return err
	}
	rest := checks.Leftovers(slices.Collect(maps.Keys(albums)), bare)
	if err := s.albums.SetLeftovers(rest); err != nil {
		return err
	}
	if err := s.albums.SetStrays(checks.Strays(rest, albums, bare)); err != nil {
		return err
	}
	return s.albums.SetPlains(checks.Plains(albums))
}

// again names the albums to read whether they changed or not: what could
// not be read may have been the network.
func (s *Service) again() (map[string]bool, error) {
	broken, err := s.albums.Broken()
	if err != nil {
		return nil, err
	}
	uncovered, err := s.albums.Uncovered()
	if err != nil {
		return nil, err
	}
	marked, err := s.albums.Reread()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, folder := range slices.Concat(broken, uncovered, marked) {
		out[folder] = true
	}
	return out, nil
}

// want works out, for every album, the folder the path rules want, and
// keeps those that differ for the maintenance page. All albums each time,
// as the rules may have changed since the last scan.
func (s *Service) want() error {
	folders, err := s.albums.Folders()
	if err != nil {
		return err
	}
	firsts, among, err := s.firstTracks()
	if err != nil {
		return err
	}
	wanted := map[string]model.Wanted{}
	users := usersOf(folders)
	for _, f := range firsts {
		to, err := place(s.rules, f, among)
		if err != nil {
			return err
		}
		if to.dir == "" {
			wanted[f.folder] = model.Wanted{NoPath: true}
			continue
		}
		if to.dir == f.folder {
			continue
		}
		users.want(f.folder, to.dir)

		when, err := s.escaped(f, among)
		if err != nil {
			return err
		}
		wanted[f.folder] = model.Wanted{Path: to.dir, Rule: when}
	}

	// A folder another album is in, or several want, is no proposal: two
	// albums %aunique cannot tell apart would end up in one.
	for folder, w := range wanted {
		if users.clash(folder, w.Path) {
			delete(wanted, folder)
		}
	}
	return s.albums.SetWanted(wanted)
}

// escaped is the condition of the special rule an album did not follow,
// perhaps on purpose, e.g. a soundtrack beside its artist: when the
// general rule wants it where it is. "" otherwise, also when the general
// rule gives no name; then it is a plain mistake. "ann/Fog" for
// "Ann/Fog" still escaped only the special rule.
func (s *Service) escaped(f first, among *paths.Catalogue) (string, error) {
	when, general, err := s.rules.Special(f.tags, path.Ext(f.name), among, f.folder)
	if errors.Is(err, paths.ErrTags) {
		return "", nil
	}
	if err != nil || !model.SameAnyCase(path.Dir(general), f.folder) {
		return "", err
	}
	return when, nil
}

// first is the first readable track of an album.
type first struct {
	folder, name string
	tags         model.Tags
}

// firstTracks reads the first track of every album, and puts them all in
// a catalogue for %aunique: an album's path depends on the others.
func (s *Service) firstTracks() ([]first, *paths.Catalogue, error) {
	var out []first
	among := paths.NewCatalogue()
	err := s.albums.FirstTracks(func(folder, name string, tags model.Tags) error {
		out = append(out, first{folder: folder, name: name, tags: tags})
		among.Add(folder, tags)
		return nil
	})
	return out, among, err
}

// hints works the proposals out, see Hints.
func (s *Service) hints() ([]model.Hint, error) {
	cards, err := s.albums.Cards()
	if err != nil {
		return nil, err
	}
	wanted, err := s.albums.Wanted()
	if err != nil {
		return nil, err
	}

	// A scan midway may have stored an album where an older proposal
	// wanted another: no move onto a folder in the catalogue.
	taken := make(map[string]bool, len(cards))
	var all []string
	for _, c := range cards {
		taken[model.FolderForm(c.Folder)] = true
		all = append(all, c.Folder)
	}
	shut, err := s.albums.Shut()
	if err != nil {
		return nil, err
	}
	hidden, others := shut.Set(), checks.DiscsOf(shut)
	// What is not seen now is no copy: the other one may be all there is.
	cards = slices.DeleteFunc(cards, func(c model.Card) bool { return hidden.Holds(c.Folder) })
	// A hint is large: grown step by step, the list is copied over and over.
	out := make([]model.Hint, 0, hintsEach*len(cards))
	for _, c := range cards {
		want := wanted[c.Folder]
		if taken[model.FolderForm(want.Path)] {
			want = model.Wanted{}
		}
		out = append(out, checks.Hints(known(c, want, hidden, others))...)
	}
	contents, err := s.albums.Contents()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Twins(cards, contents)...)
	out = append(out, checks.Clashes(cards, contents)...)

	rest, err := s.albums.Leftovers()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Bare(rest, all)...)

	strays, err := s.albums.Strays()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.Lyrics(strays, cards)...)

	plains, err := s.albums.Plains()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.PlainHints(plains, cards)...)

	if s.loud.meter != nil {
		loudless, err := s.loudless()
		if err != nil {
			return nil, err
		}
		out = append(out, checks.LoudHints(loudless, cards)...)
	}

	files, err := s.fileHints(cards)
	return append(out, files...), err
}

// fileHints are those about what the files themselves are: misnamed, damaged,
// made from a lossy one, sounding like another recording.
func (s *Service) fileHints(cards []model.Card) ([]model.Hint, error) {
	misnamed, err := s.albums.Misnamed()
	if err != nil {
		return nil, err
	}
	out := checks.EndingHints(misnamed, cards)

	damaged, err := s.albums.Damaged()
	if err != nil {
		return nil, err
	}
	out = append(out, checks.DamagedHints(damaged, cards)...)

	fakes, err := s.fakeHints(cards)
	if err != nil {
		return nil, err
	}
	out = append(out, fakes...)

	heard, err := s.soundHints(cards)
	return append(out, heard...), err
}

// readAll opens the files of many albums at once and stores them in
// batches:
//
//	folders ─► workers read files ─► one writer ─► kontor.db
func (s *Service) readAll(ctx context.Context, folders []string, files map[string][]model.File, same map[string]bool) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	todo, done := make(chan string), make(chan model.Entry)
	go func() {
		defer close(todo)
		for _, folder := range folders {
			select {
			case todo <- folder:
			case <-ctx.Done():
				return
			}
		}
	}()

	var workers sync.WaitGroup
	for range runtime.NumCPU() {
		workers.Go(func() {
			for folder := range todo {
				found, err := scan.Read(s.folders, model.Place{Root: model.RootLibrary, Rel: folder}, files[folder])
				if err != nil {
					cancel(err)
					return
				}
				done <- s.entry(found)
			}
		})
	}
	go func() {
		workers.Wait()
		close(done)
	}()

	// After an error the rest is taken in but not stored, so no worker hangs.
	if err := s.store(done, len(folders), same); err != nil {
		cancel(err)
		for range done {
		}
	}
	return context.Cause(ctx)
}

// entry sums a folder up for the catalogue, with its cover. A cover that
// cannot be read is left out and read again next time.
func (s *Service) entry(found model.Folder) model.Entry {
	entry := checks.Entry(found)
	var err error
	if entry.Cover, err = scan.AlbumCover(s.folders, entry); err != nil {
		slog.Warn("cover", "folder", found.Place.Rel, "err", err)
	}
	return entry
}

// store writes the albums read; same are those whose files are as before.
func (s *Service) store(done <-chan model.Entry, total int, same map[string]bool) error {
	stored := 0
	var pending []model.Entry
	flush := func() error {
		err := s.albums.Renew(pending, same)
		stored += len(pending)
		pending = pending[:0]
		slog.Info("library read", "albums", stored, "of", total)
		s.progress.reading(stored, total)
		return err
	}

	for entry := range done {
		pending = append(pending, entry)
		if len(pending) < batch {
			continue
		}
		if err := flush(); err != nil {
			return err
		}
	}
	if len(pending) == 0 {
		return nil
	}
	return flush()
}

// Difference is an album beets and the catalogue do not agree on.
type Difference struct {
	Folder string
	What   string // "only in beets", "tracks" …
	Beets  string
	Kontor string
}

// FromBeets takes over what only the library.db of beets knows, and reports
// where it differs from the files. Run it after a scan.
func (s *Service) FromBeets(file string) ([]Difference, error) {
	known, err := beets.Read(file)
	if err != nil {
		return nil, err
	}
	all, err := s.albums.All()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNoScan
	}

	known = inLibrary(known, all)
	// Of two albums in one folder the first keeps its notes; compare
	// reports the second.
	notes := make([]model.Note, 0, len(known))
	noted := map[string]bool{}
	for _, album := range known {
		if !album.Outside && !noted[album.Note.Folder] {
			notes = append(notes, album.Note)
			noted[album.Note.Folder] = true
		}
	}
	if err := s.albums.Note(notes); err != nil {
		return nil, err
	}
	return compare(known, all), nil
}

// inLibrary gives each album of beets the folder it has on disk. beets may
// know it in another case ("AIR" for "Air"), which a disk on the network
// does not tell apart, or with "ö" as one code point where the disk has two.
// Rows of one album that end up in one folder are one.
func inLibrary(known []beets.Album, all []model.Album) []beets.Album {
	disk := foldersOf(all)

	// The nearer to the disk, the earlier: of two albums in one folder the first
	// keeps its notes.
	type placed struct {
		beets.Album
		step match
	}
	sorted := make([]placed, len(known))
	for i, album := range known {
		sorted[i].Album, sorted[i].step = disk.place(album)
	}
	slices.SortStableFunc(sorted, func(a, b placed) int { return cmp.Compare(a.step, b.step) })

	type spot struct {
		id     int64
		folder string
	}
	var out []beets.Album
	at := map[spot]int{}
	for _, album := range sorted {
		key := spot{album.ID, album.Note.Folder}
		if i, found := at[key]; found {
			out[i] = joined(out[i], album.Album)
			continue
		}
		at[key] = len(out)
		out = append(out, album.Album)
	}
	return out
}

// match is how far a folder of beets is from the one on disk, the nearest first.
type match int

const (
	asWritten match = iota // also a folder the disk does not have
	otherForm
	otherCase
	otherBoth
)

// onDisk are the folders of the albums, to find those of beets among them.
// byForm and byBoth have "" where several folders are meant.
type onDisk struct {
	exact  map[string]bool
	byForm map[string]string // by model.FolderForm
	byCase map[string]string // of several, the last by name
	byBoth map[string]string // by model.AnyCaseForm
}

func foldersOf(all []model.Album) onDisk {
	out := onDisk{exact: map[string]bool{}, byForm: map[string]string{}, byCase: map[string]string{}, byBoth: map[string]string{}}
	for _, album := range all {
		out.exact[album.Folder] = true
		onlyOne(out.byForm, model.FolderForm(album.Folder), album.Folder)
		onlyOne(out.byBoth, model.AnyCaseForm(album.Folder), album.Folder)

		// ToLower would make all odd bytes of a name the same.
		if utf8.ValidString(album.Folder) {
			lower := strings.ToLower(album.Folder)
			out.byCase[lower] = max(out.byCase[lower], album.Folder)
		}
	}
	return out
}

// onlyOne keeps the folder of a key, or "" once there is a second.
func onlyOne(folders map[string]string, key, folder string) {
	if _, several := folders[key]; several {
		folder = ""
	}
	folders[key] = folder
}

// find looks for a folder of beets on disk, the nearest match first. One the
// disk does not have stays as written.
func (d onDisk) find(folder string) (string, match) {
	if d.exact[folder] {
		return folder, asWritten
	}
	if found := d.byForm[model.FolderForm(folder)]; found != "" {
		return found, otherForm
	}
	if found := d.byCase[strings.ToLower(folder)]; found != "" && utf8.ValidString(folder) {
		return found, otherCase
	}
	if found := d.byBoth[model.AnyCaseForm(folder)]; found != "" {
		return found, otherBoth
	}
	return folder, asWritten
}

// place moves an album of beets to its folder on disk. One outside the library
// has an absolute path, which no folder there matches.
func (d onDisk) place(album beets.Album) (beets.Album, match) {
	folder, step := d.find(album.Note.Folder)

	// Only another case is told: the Unicode forms look the same.
	if !model.SameFolder(album.Note.Folder, folder) {
		album.BeetsFolder = album.Note.Folder
	}
	album.Note.Folder = folder
	return album, step
}

// joined is one album of beets whose rows name its folder in two ways.
func joined(first, more beets.Album) beets.Album {
	first.Tracks += more.Tracks
	first.Note.Instrumental = append(first.Note.Instrumental, more.Note.Instrumental...)
	first.Note.Source = cmp.Or(first.Note.Source, more.Note.Source)
	first.BeetsFolder = cmp.Or(first.BeetsFolder, more.BeetsFolder)
	return first
}

func compare(known []beets.Album, all []model.Album) []Difference {
	have := make(map[string]model.Album, len(all))
	for _, album := range all {
		have[album.Folder] = album
	}

	var out []Difference
	seen := map[string]bool{}
	for _, theirs := range known {
		folder := theirs.Note.Folder
		if theirs.Outside {
			out = append(out, Difference{Folder: folder, What: "outside the library"})
			continue
		}
		if seen[folder] {
			out = append(out, Difference{Folder: folder, What: "several albums in beets"})
			continue
		}
		seen[folder] = true
		ours, ok := have[folder]
		if !ok {
			out = append(out, Difference{Folder: folder, What: "only in beets"})
			continue
		}
		delete(have, folder)
		if theirs.BeetsFolder != "" {
			out = append(out, Difference{Folder: folder, What: "folder", Beets: theirs.BeetsFolder, Kontor: folder})
		}
		out = append(out, fieldDiffs(theirs, ours)...)
	}
	for _, folder := range slices.Sorted(maps.Keys(have)) {
		out = append(out, Difference{Folder: folder, What: "only on disk"})
	}
	return out
}

func fieldDiffs(theirs beets.Album, ours model.Album) []Difference {
	var out []Difference
	for _, field := range []struct{ what, theirs, ours string }{
		{"tracks", strconv.Itoa(theirs.Tracks), strconv.Itoa(ours.Tracks)},
		{"artist", theirs.Artist, ours.Artist},
		{"title", theirs.Title, ours.Title},
		{"year", strconv.Itoa(theirs.Year), strconv.Itoa(ours.Year)},
		{"release", strings.ToLower(theirs.ReleaseID), strings.ToLower(ours.ReleaseID)},
	} {
		if field.theirs != field.ours {
			out = append(out, Difference{Folder: ours.Folder, What: field.what, Beets: field.theirs, Kontor: field.ours})
		}
	}
	return out
}

// identify makes sure the folder is the library Kontor marked. A catalogue
// that knows no mark yet takes the one the folder carries, which writes
// only to kontor.db, so a read-only library is guarded from then on too.
func (s *Service) identify() error {
	found, err := scan.Mark(s.folders)
	if err != nil {
		return err
	}
	is, err := s.marks.Compare(found)
	if err != nil {
		return err
	}
	if is == repos.LibraryOther {
		return ErrNotLibrary
	}
	return nil
}

// Found is how many albums and folders have a hint, each once.
func (s *Service) Found() (model.Count, error) {
	hints, err := s.Hints()
	if err != nil {
		return model.Count{}, err
	}
	kinds := map[string][]model.HintKind{}
	for _, h := range hints {
		kinds[h.Card.Folder] = append(kinds[h.Card.Folder], h.Kind)
	}
	return model.CountHints(kinds), nil
}
