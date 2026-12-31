package albumcare

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// Many albums get the same wish (T-01, T-04), each as a change of its own,
// all with the number of the run:
//
//	AskMany ─► job: plan from the catalogue ─► Many: one preview for all
//	AskMove ─► job: plan from catalogue and folders (move.go)
//	AskRun  ─► job: per album: still as shown? ─► preview, apply (many_run.go)
//	AskBack ─► job: per change of the run: undo
//
// Plan and progress are in memory: a restart forgets them, the history keeps
// the changes.

const (
	askPlan jobs.Kind = "library.many.plan"
	askRun  jobs.Kind = "library.many.run"
)

var (
	// ErrBusy means a run goes on: there is one at a time.
	ErrBusy = model.Unavailable("another run goes on")
	// ErrNonePicked means no album is picked.
	ErrNonePicked = model.BadInput("no album is picked")
)

// Purpose says what a run is for.
type Purpose string

const (
	ForTags  Purpose = "tags"  // the owner's fields on the picked albums
	ForNames Purpose = "names" // one spelling for a name
	ForWords Purpose = "words" // .txt of the picked albums become .lrc
	ForBack  Purpose = "back"  // taking a run back
	ForLoud  Purpose = "loud"  // the loudness measured for albums (Z-04)
	ForMove  Purpose = "move"  // albums to where the path rules want them
	// ForGenres writes what the genre rules change.
	ForGenres Purpose = "genres"
)

// Stage is how far the run is.
type Stage string

const (
	StageNone     Stage = ""
	StagePlanning Stage = "planning"
	StagePlanned  Stage = "planned"
	StageRunning  Stage = "running"
	StageDone     Stage = "done"
)

// Edited is one tag of an album before and after, as a preview shows it.
type Edited struct{ Tag, Was, Will string }

// Planned is an album of the preview.
type Planned struct {
	Folder, Title string
	Rows          []Edited
	// Dir is the folder the path rules want once the tags are written, if the
	// wish changes it; nothing moves.
	Dir string

	stamp string
	tags  map[string]model.Tags // by file
	root  string                // the folder of the whole album, above its discs
}

// Alike is one change of a tag and the albums it happens to.
type Alike struct {
	Edited
	Albums int
}

// Many is the preview or the run there is.
type Many struct {
	Stage   Stage
	Purpose Purpose
	Total   int // albums to write, or changes to take back
	Done    int
	Skipped []Skip
	Err     string // why it ended early, or ""
	GaveUp  bool   // the run broke down the program each time and is dropped
	Run     int64  // the number its changes have
	Stopped bool   // it ended before all were tried

	ID        int64 // of the preview, for AskRun
	Albums    []Planned
	Alike     []Alike // most albums first
	Unchanged int     // picked albums that have it all already
	Changed   int     // albums of Albums, whatever their discs
	Moved     int     // albums the path rules would want elsewhere

	Moves   []AlbumMove // of ForMove, instead of Albums
	Pairs   []Pair      // of ForTwice, instead of Albums
	Unsure  []Unsure    // albums there twice of which none is proposed
	Movable []string    // of a run of tags: the albums the rules now want elsewhere

	CanSample bool      // the preview has more albums than a sample
	Splits    bool      // of moves: none is offered, as it would leave a folder in two spellings
	Tried     []Tried   // of a run on a sample: its albums
	Remaining Remainder // what waits after a sample, see AskRest
	splits    bool      // of a preview of moves: its sample may not go alone
}

// wishes is what an album gets, by file.
type wishes func(entry model.Entry) map[string]model.Tags

// many is the state of the runs; off without UseRuns.
type many struct {
	log   *repos.Changes
	queue *jobs.Queue

	mu    sync.Mutex
	now   Many
	plans int64
	form  jobs.Once[ManyForm]
	// broken is the run whose taking back was broken off last, or 0.
	broken int64
	// left are, by folder of the run, its tasks that are not done yet.
	left map[string]int
	rest *remainder // of the last sample, or nil
	// apart says the run goes folder by folder, as a move and taking it back
	// do: its discs are not counted as one.
	apart bool

	spellings jobs.Once[Groups]
}

// UseRuns lets the owner change many albums at once. queue must be one of its
// own: a run takes long. Call it after UseChanges, before the pages are served.
func (s *Service) UseRuns(log *repos.Changes, queue *jobs.Queue) {
	// Numbers of previews start anew with each program: an old page fits none.
	s.many = &many{log: log, queue: queue, plans: time.Now().UnixNano()}
	s.lib.FollowRuns(func() bool { return queue.Busy(askRun, "") })
	jobs.ResumeData(queue, askRun, s.comeBack)
}

// CanRun says whether files may be written now, if by a run that waits for
// none: while one goes on, a further one is ErrBusy.
func (s *Service) CanRun() bool {
	return s.many != nil && s.many.queue.Serving() && s.edits.queue != nil
}

// ManyForm is what the picked albums have in the fields of an album.
type ManyForm struct {
	Fields []library.Field
	Albums int
}

const askForm jobs.Kind = "library.many.form"

// ManyForm returns the fields of the picked albums; ErrCounting while they are
// still read.
func (s *Service) ManyForm() (ManyForm, error) {
	if s.many == nil {
		return ManyForm{}, library.ErrReadOnly
	}
	return s.many.form.Get(s.cache.queue, s.cache.beat, askForm, "", s.readForm)
}

func (s *Service) readForm() (ManyForm, error) {
	folders, err := s.albums.Picked()
	if err != nil || len(folders) == 0 {
		return ManyForm{}, cmp.Or(err, error(ErrNonePicked))
	}

	fields, err := s.lib.SharedFields(folders)
	return ManyForm{Fields: fields, Albums: len(folders)}, err
}

// AskMany queues the preview of a wish for every picked album. shownAs are the
// fields as the form showed them: only what differs from them is a wish, and a
// field that differs from album to album is left alone while empty.
func (s *Service) AskMany(want library.Wanted, shownAs []library.Field) error {
	tags, err := want.Common(library.Form{Fields: shownAs})
	if err != nil {
		return err
	}
	if len(tags) == 0 {
		return library.ErrSame
	}
	folders, err := s.albums.Picked()
	if err != nil || len(folders) == 0 {
		return cmp.Or(err, error(ErrNonePicked))
	}

	return s.askPreview(ForTags, folders, func(entry model.Entry) map[string]model.Tags {
		out := map[string]model.Tags{}
		for _, track := range entry.Tracks {
			if track.Problem == "" {
				out[track.Name] = tags
			}
		}
		return out
	})
}

// askPreview queues working out what a wish does to these albums, all of them
// for nil.
func (s *Service) askPreview(why Purpose, folders []string, wish wishes) error {
	return s.ask(why, func(ctx context.Context) (Many, error) { return s.plan(ctx, folders, wish) })
}

// ask queues working out a preview.
func (s *Service) ask(why Purpose, work func(context.Context) (Many, error)) error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.queue.Busy(askRun, "") {
		return ErrBusy
	}

	m.queue.Stop(askPlan, "")
	m.plans++
	id := m.plans
	if err := m.queue.Add(jobs.Job{Kind: askPlan, Run: func(ctx context.Context) error {
		planned, err := work(ctx)
		m.planned(id, planned, err)
		return nil
	}}); err != nil {
		return err
	}
	m.now = Many{Stage: StagePlanning, Purpose: why, ID: id}
	m.rest = nil
	return nil
}

// planned keeps the preview of a plan, unless another was asked for since.
func (m *many) planned(id int64, plan Many, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now.ID != id {
		return
	}
	m.now.Stage, m.now.Albums, m.now.Alike, m.now.Unchanged = StagePlanned, plan.Albums, plan.Alike, plan.Unchanged
	m.now.Changed, m.now.Moved = plan.Changed, plan.Moved
	m.now.Moves, m.now.Skipped = plan.Moves, plan.Skipped
	m.now.Pairs, m.now.Unsure = plan.Pairs, plan.Unsure
	m.now.Total = len(plan.Albums) + len(plan.Moves)
	whole, _ := m.previewed()
	in, _ := sampleOf(whole.folders())
	m.now.CanSample = in != nil && !plan.splits
	m.now.Splits = in != nil && plan.splits
	if err != nil {
		m.now.Err = err.Error()
	}
}

// Many returns the preview or run there is.
func (s *Service) Many() Many {
	if s.many == nil {
		return Many{}
	}
	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	out := s.many.now
	if err := s.many.queue.Err(askRun, ""); out.Stage == "" && errors.Is(err, jobs.ErrGivenUp) {
		return Many{Stage: StageDone, GaveUp: true}
	}
	out.Skipped = slices.Clone(out.Skipped)
	out.Tried = s.many.tried()
	if s.many.rest != nil {
		out.Remaining = s.many.rest.Remainder
	}
	// Its last act is to say so: until the queue lets go of it, nothing can be
	// taken back, and a page would show the end without that button.
	if out.Stage == StageDone && s.many.queue.Busy(askRun, "") {
		out.Stage = StageRunning
		return out
	}
	if out.Stage == StageDone && !s.many.apart {
		s.many.inAlbums(&out)
	}
	return out
}

// tried are the albums of a sample, those that moved under their new folder;
// the caller holds m.mu.
func (m *many) tried() []Tried {
	out := slices.Clone(m.now.Tried)
	for i, one := range out {
		if len(one.To) > 0 && m.left[string(one.Folder)] == 0 {
			out[i].Folder = one.To
		}
	}
	return out
}

// inAlbums counts the albums of a run that ended, not its folders: one on
// several discs is one, and done once all of them are.
//
//	Ann/Fog/CD1 done, Ann/Fog/CD2 skipped ─► 0 of 1 album
func (m *many) inAlbums(now *Many) {
	albums := checks.Together(slices.Collect(maps.Keys(m.left)))
	done := 0
	for _, album := range albums {
		if !slices.ContainsFunc(album.Folders, func(folder string) bool { return m.left[folder] > 0 }) {
			done++
		}
	}
	now.Done, now.Total = done, len(albums)
}

// plan reads the catalogue, not the files: what each album would get.
func (s *Service) plan(ctx context.Context, folders []string, wish wishes) (Many, error) {
	cards, err := s.albums.Cards()
	if err != nil {
		return Many{}, err
	}
	byFolder := make(map[string]model.Card, len(cards))
	for _, c := range cards {
		byFolder[c.Folder] = c
	}
	m, err := s.newMover()
	if err != nil {
		return Many{}, err
	}

	var out Many
	alike := map[Edited][]string{} // the folders it happens to
	err = s.eachAlbum(folders, byFolder, func(entry model.Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		one, err := s.planOne(entry, wish(entry), m)
		if err != nil {
			return err
		}
		if len(one.Rows) == 0 {
			out.Unchanged++
			return nil
		}
		for _, row := range one.Rows {
			alike[row] = append(alike[row], one.Folder)
		}
		out.Albums = append(out.Albums, one)
		return nil
	})
	out.Alike = mostFirst(alike)
	out.countAlbums(folders)
	return out, err
}

// countAlbums counts a preview of folders in albums, as the run will.
func (m *Many) countAlbums(folders []string) {
	var changed, moved []string
	for _, one := range m.Albums {
		changed = append(changed, one.Folder)
		if one.Dir != "" {
			moved = append(moved, one.Folder)
		}
	}
	m.Changed, m.Moved = len(checks.Together(changed)), len(checks.Together(moved))
	// A wish for all albums (nil) tells nothing of those it leaves.
	m.Unchanged = 0
	if folders != nil {
		m.Unchanged = len(checks.Together(folders)) - m.Changed
	}
}

// eachAlbum calls visit with every album of folders, its tracks in order.
func (s *Service) eachAlbum(folders []string, cards map[string]model.Card, visit func(model.Entry) error) error {
	var entry model.Entry
	var failed error
	send := func() {
		if failed == nil && entry.Album.Folder != "" {
			failed = visit(entry)
		}
	}
	err := s.albums.Tagged(folders, func(folder string, track model.TrackRow) {
		if folder != entry.Album.Folder {
			send()
			card := cards[folder]
			entry = model.Entry{Album: model.Album{Folder: folder, Artist: card.Artist, Title: card.Title}}
		}
		entry.Tracks = append(entry.Tracks, track)
	})
	send()
	return cmp.Or(err, failed)
}

// planOne is what a wish changes of one album.
func (s *Service) planOne(entry model.Entry, tags map[string]model.Tags, among *mover) (Planned, error) {
	out := Planned{Folder: entry.Album.Folder, Title: entry.Album.HistoryName(), stamp: checks.Stamp(entry), tags: map[string]model.Tags{}}
	seen := map[Edited]bool{}
	var name string // the first file that can be read; it names the folder
	var was, will model.Tags
	for _, track := range entry.Tracks {
		if track.Problem != "" {
			continue
		}
		changed := model.Tags{}
		for name, values := range tags[track.Name] {
			if slices.Equal(track.Tags[name], values) {
				continue
			}
			changed[name] = values
			row := Edited{Tag: name, Was: strings.Join(track.Tags[name], library.Between), Will: strings.Join(values, library.Between)}
			if !seen[row] {
				seen[row] = true
				out.Rows = append(out.Rows, row)
			}
		}
		if name == "" {
			name, was, will = track.Name, track.Tags, merged(track.Tags, tags[track.Name])
		}
		if len(changed) > 0 {
			out.tags[track.Name] = changed
		}
	}
	slices.SortFunc(out.Rows, byTag)
	if len(out.Rows) == 0 {
		return out, nil
	}

	var err error
	out.root = among.rootOf(out.Folder)
	out.Dir, err = s.movedBy(out.root, path.Ext(name), was, will, among.among)
	return out, err
}

// merged is the tags of a track with a wish.
func merged(now, wish model.Tags) model.Tags {
	out := maps.Clone(now)
	for name, values := range wish {
		if len(values) == 0 {
			delete(out, name)
			continue
		}
		out[name] = values
	}
	return out
}

// movedBy is the folder the path rules want for the new tags, if it is another
// than for the old ones; "" else. A disc folder is part of the album's folder:
//
//	"Ann/Fog/CD1" ─► Ann/Fog
func (s *Service) movedBy(folder, ext string, was, will model.Tags, among *paths.Catalogue) (string, error) {
	old, err := s.dirFor(folder, ext, was, among)
	if err != nil {
		return "", err
	}
	dir, err := s.dirFor(folder, ext, will, among)
	if err != nil || dir == "" || model.SameFolder(old, dir) || model.SameFolder(dir, path.Clean(folder)) {
		return "", err
	}
	return dir, nil
}

// dirFor is the folder the rules want for an album in folder, told by these
// tags of a track; "" when they give no path.
func (s *Service) dirFor(folder, ext string, tags model.Tags, among *paths.Catalogue) (string, error) {
	track, err := s.rules.TrackAmong(tags, ext, among, folder)
	if errors.Is(err, paths.ErrTags) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dir := path.Dir(track)
	if model.SameFolder(dir, folder) {
		dir = folder
	}
	return albumDir(dir), nil
}

// albumDir is dir without a disc folder of the rules.
func albumDir(dir string) string {
	if checks.IsDisc(path.Base(dir)) {
		return path.Dir(dir)
	}
	return dir
}

func byTag(a, b Edited) int {
	return cmp.Or(cmp.Compare(a.Tag, b.Tag), cmp.Compare(a.Will, b.Will), cmp.Compare(a.Was, b.Was))
}

func mostFirst(alike map[Edited][]string) []Alike {
	out := make([]Alike, 0, len(alike))
	for row, folders := range alike {
		out = append(out, Alike{Edited: row, Albums: len(checks.Together(folders))})
	}
	slices.SortFunc(out, func(a, b Alike) int { return cmp.Or(cmp.Compare(b.Albums, a.Albums), byTag(a.Edited, b.Edited)) })
	return out
}
