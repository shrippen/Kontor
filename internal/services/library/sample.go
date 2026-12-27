package library

import (
	"kontor/internal/checks"
	"kontor/internal/model"
)

// A preview over many albums may be tried on its first few, as they are listed;
// discs of an album count as one and stay together:
//
//	preview ─► AskSample ─► an ordinary run over the first SampleSize albums
//	        └► the others wait ─► AskRest ─► a run of its own, as previewed
//
// The others are in memory, as the preview is: a restart or a new preview
// forgets them.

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
	moves     []model.Relocating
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
	first.moves, other.moves = cut(p.moves, in, func(one model.Relocating) string { return one.Folder })
	first.discs, other.discs = cut(p.discs, in, func(one keptDisc) string { return string(one.Folder) })

	for _, album := range checks.Together(first.folders()) {
		first.tried = append(first.tried, named(album.Folders[0]))
	}
	other.tried = nil
	return first, &remainder{Remainder: Remainder{Albums: left, Purpose: p.purpose}, write: other}, true
}

// previewed is the whole preview that waits, and how the page lists its albums;
// the caller holds m.mu.
func (m *many) previewed() (toWrite, func(string) Tried) {
	out := toWrite{purpose: m.now.Purpose, unchanged: m.now.Unchanged, albums: m.now.Albums}
	named := map[string]Tried{}
	for _, one := range m.now.Albums {
		named[one.Folder] = Tried{Folder: []byte(one.Folder), Title: one.Title}
	}
	for i, move := range m.now.Moves {
		out.moves = append(out.moves, model.Relocating{Seq: i, Folder: move.Folder, Title: move.Title, Stamp: move.stamp, State: model.MoveWaiting})
		named[move.Folder] = Tried{Folder: []byte(move.Folder), To: []byte(move.To), Title: move.Title}
	}
	return out, func(folder string) Tried { return named[folder] }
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
	if !s.canRun() {
		return ErrReadOnly
	}
	// A sample of a move that stopped waits to go on first: the rest would take
	// its place.
	stopped, err := s.Unfinished()
	if err != nil {
		return err
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	rest := m.rest
	if rest == nil || rest.ID != id || rest.Purpose == ForMove && stopped.Waiting > 0 {
		return ErrNoEdit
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
	return s.startWrite(rest.write, run, nil)
}

// dropRest forgets what a sample left: another preview takes its place.
func (s *Service) dropRest() {
	if s.many == nil {
		return
	}
	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	s.many.rest = nil
}
