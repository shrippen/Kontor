package albumcare

import (
	"maps"
	"slices"

	"kontor/internal/checks"
	"kontor/internal/services/library"
)

// A preview over many albums may be tried on its first few, as they are listed;
// discs of an album count as one and stay together:
//
//	preview ─► AskSample ─► an ordinary run over the first SampleSize albums
//	        └► the others wait ─► AskRest ─► a run of its own, as previewed
//
// Albums of the sample that a run of tags did not get to wait with the others;
// those of a move wait to go on, previews of loudness on their page. The others
// are in memory, as the preview is: a restart or a new preview forgets them.

// SampleSize is how many albums a run is tried on.
const SampleSize = 5

// share is how much of a preview a run writes.
type share int

const (
	everyAlbum share = iota
	sampleOnly
)

// toWrite is what one run writes of a preview: one of albums, moves and discs.
type toWrite struct {
	purpose   Purpose
	unchanged int
	albums    []Planned
	moves     []AlbumMove
	held      map[string]string // of moves: folder → the other spelling it would meet
	discs     []keptDisc
	tried     []Tried // the albums of a sample
}

// Tried is an album of a sample, for the page to link.
type Tried struct {
	Folder []byte `json:"folder"` // one disc of it
	To     []byte `json:"to,omitempty"`
	Title  string `json:"title"`
}

// Link is the folder of the album as it is now.
func (t Tried) Link() string { return string(t.Folder) }

// Remainder is what waits after a sample.
type Remainder struct {
	ID      int64 // for AskRest
	Albums  int
	Purpose Purpose
}

// remainder is the Remainder with what it will write.
type remainder struct {
	Remainder
	write toWrite

	run    int64     // of the sample
	sample []Planned // of tags: what it was to write
}

// sampleOf are the folders of the first albums of a list, and how many albums
// are left; none if the list holds no more than a sample.
func sampleOf(folders []string) (in map[string]bool, left int) {
	albums := checks.Together(folders)
	if len(albums) <= SampleSize {
		return nil, 0
	}
	of := map[string][]string{} // folder → all folders of its album
	for _, album := range albums {
		for _, folder := range album.Folders {
			of[folder] = album.Folders
		}
	}

	in = map[string]bool{}
	taken := 0
	for _, folder := range folders {
		if in[folder] || taken == SampleSize {
			continue
		}
		taken++
		for _, disc := range of[folder] {
			in[disc] = true
		}
	}
	return in, len(albums) - SampleSize
}

// cut parts a list into what belongs to the sample and the rest.
func cut[T any](all []T, in map[string]bool, folder func(T) string) (first, rest []T) {
	for _, one := range all {
		if in[folder(one)] {
			first = append(first, one)
			continue
		}
		rest = append(rest, one)
	}
	return first, rest
}

func (p toWrite) folders() (out []string) {
	for _, one := range p.albums {
		out = append(out, one.Folder)
	}
	for _, one := range p.moves {
		out = append(out, one.Folder)
	}
	for _, one := range p.discs {
		out = append(out, string(one.Folder))
	}
	return out
}

// trial cuts a sample off a batch; named tells of each folder how the page
// lists it. ok is false where there are too few albums.
func (p toWrite) trial(named func(folder string) Tried) (first toWrite, rest *remainder, ok bool) {
	in, left := sampleOf(p.folders())
	if in == nil {
		return first, nil, false
	}
	first, other := p, p
	first.albums, other.albums = cut(p.albums, in, func(one Planned) string { return one.Folder })
	first.moves, other.moves = cut(p.moves, in, func(one AlbumMove) string { return one.Folder })
	first.discs, other.discs = cut(p.discs, in, func(one keptDisc) string { return string(one.Folder) })

	for _, album := range checks.Together(first.folders()) {
		first.tried = append(first.tried, named(album.Folders[0]))
	}
	other.tried = nil
	rest = &remainder{Remainder: Remainder{Albums: left, Purpose: p.purpose}, write: other, sample: first.albums}
	return first, rest, true
}

// previewed is the whole preview that waits, and how the page lists its albums;
// the caller holds m.mu.
func (m *many) previewed() (toWrite, func(string) Tried) {
	out := toWrite{purpose: m.now.Purpose, unchanged: m.now.Unchanged, albums: m.now.Albums}
	named := map[string]Tried{}
	for _, one := range m.now.Albums {
		named[one.Folder] = Tried{Folder: []byte(one.Folder), Title: one.Title}
	}
	out.moves = m.now.Moves
	for _, move := range m.now.Moves {
		named[move.Folder] = Tried{Folder: []byte(move.Folder), To: []byte(move.To), Title: move.Title}
	}
	return out, func(folder string) Tried { return named[folder] }
}

// settle names of a sample that ended only what it tried: a folder of which
// nothing was done or left out was not. Its albums of tags join the rest.
//
//	Ann/A done, Ann/B not got to ─► A is tried, B waits
func (m *many) settle() {
	if len(m.now.Tried) == 0 {
		return
	}
	untried := map[string]bool{}
	for folder, left := range m.left {
		skipped := slices.ContainsFunc(m.now.Skipped, func(one Skip) bool { return one.Folder == folder })
		untried[folder] = left > 0 && !skipped
	}

	// An album begun on one disc is named.
	begun := map[string]bool{}
	for _, album := range checks.Together(slices.Collect(maps.Keys(m.left))) {
		if !slices.ContainsFunc(album.Folders, func(f string) bool { return !untried[f] }) {
			continue
		}
		for _, folder := range album.Folders {
			begun[folder] = true
		}
	}
	m.now.Tried = slices.DeleteFunc(slices.Clone(m.now.Tried), func(one Tried) bool { return !begun[string(one.Folder)] })
	m.giveBack(untried)
}

// giveBack puts the albums of tags the sample did not try before the rest.
func (m *many) giveBack(untried map[string]bool) {
	rest := m.rest
	if rest == nil || rest.run != m.now.Run || rest.Purpose != m.now.Purpose {
		return
	}
	back, _ := cut(rest.sample, untried, func(one Planned) string { return one.Folder })
	rest.sample = nil
	rest.write.albums = append(back, rest.write.albums...)
	rest.Albums = len(checks.Together(rest.write.folders()))
}

// held are the moves of a part of a preview that would leave one folder in two
// spellings without the others, each with the other one.
func (m *mover) held(moves []AlbumMove) map[string]string {
	check := Many{Moves: slices.Clone(moves)}
	m.spelled(&check)
	out := map[string]string{}
	for _, one := range check.Skipped {
		out[one.Folder] = one.Other
	}
	return out
}

// sampleStands says whether the moves of the sample may be made alone.
func (m *mover) sampleStands(moves []AlbumMove) bool {
	in, _ := sampleOf(toWrite{moves: moves}.folders())
	first, _ := cut(moves, in, func(one AlbumMove) string { return one.Folder })
	return len(m.held(first)) == 0
}

// restHeld is held for the rest that waits under this number, as the folders
// are now: its sample may have been taken back.
func (s *Service) restHeld(id int64) (map[string]string, error) {
	var moves []AlbumMove
	s.many.mu.Lock()
	if rest := s.many.rest; rest != nil && rest.ID == id {
		moves = rest.write.moves
	}
	s.many.mu.Unlock()
	if len(moves) == 0 {
		return nil, nil
	}

	m, err := s.newMover()
	if err != nil {
		return nil, err
	}
	return m.held(moves), nil
}

// startWrite queues the run over these and keeps what is left, if any; the caller
// holds m.mu.
func (s *Service) startWrite(p toWrite, run int64, rest *remainder) error {
	start := s.startAlbums
	switch {
	case p.purpose == ForMove:
		start = s.startMove
	case p.purpose == ForLoud:
		start = s.startLoud
	}
	if err := start(p, run); err != nil {
		return err
	}
	s.many.rest = rest
	return nil
}

// AskRest queues what a sample left of its preview.
func (s *Service) AskRest(id int64) error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	// A sample of a move that stopped waits to go on first: the rest would take
	// its place.
	stopped, err := s.Unfinished()
	if err != nil {
		return err
	}
	held, err := s.restHeld(id)
	if err != nil {
		return err
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	rest := m.rest
	if rest == nil || rest.ID != id || rest.Purpose == ForMove && stopped.Waiting > 0 {
		return library.ErrNoEdit
	}
	// Before the loudness page counts the rest as begun.
	if m.queue.Busy(askRun, "") {
		return ErrBusy
	}
	if rest.Purpose == ForLoud && s.loud.queue.Busy(runMeasure, "") {
		return ErrLoudBusy
	}
	run, err := m.log.NextRun()
	if err != nil {
		return err
	}
	write := rest.write
	write.held = held
	return s.startWrite(write, run, nil)
}

// dropLoudRest forgets what a sample of loudness left: a new measuring takes its
// place. What another sample left stays.
func (s *Service) dropLoudRest() {
	if s.many == nil {
		return
	}
	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	if s.many.rest != nil && s.many.rest.Purpose == ForLoud {
		s.many.rest = nil
	}
}
