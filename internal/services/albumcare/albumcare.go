// Package albumcare changes many albums of the library in one run: tags,
// moves, loudness and albums that are there twice. It uses library, never the
// other way round.
package albumcare

import (
	"kontor/internal/files"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

// Service runs what is done to many albums at once. It changes a music file
// only through services/change, once the owner has seen the preview.
type Service struct {
	lib     *library.Service
	albums  *repos.Albums
	folders files.Folders
	rules   *paths.Rules
	edits   edits
	taskers taskers // see UseTasks
	tags    settings.Tags
	loud    loud                            // recomputing loudness (Z-04)
	rated   func(path string) (bool, error) // nil: ratings in MP3 are not seen
	many    *many                           // nil: no runs over many albums
	cache   cache
}

// edits is what writing needs; without a queue, that of the edits of library,
// it is off.
type edits struct {
	changes *change.Service
	queue   *jobs.Queue
}

// cache works out and keeps what pages ask for, see jobs.Once.
type cache struct {
	queue *jobs.Queue // nil: nothing is kept, and every page works it out
	beat  func() (int64, error)
}

// New returns the service for the albums of lib. From now on the discs of an
// album get its value all or none (Z-04), whoever carries a change out.
func New(lib *library.Service, albums *repos.Albums, folders files.Folders, rules *paths.Rules) *Service {
	s := &Service{lib: lib, albums: albums, folders: folders, rules: rules}
	lib.GuardDiscs(s.mayWrite, s.mayFromPage)
	return s
}

// UseChanges lets the owner change albums; queue is that of the edits of
// library. Call it before the pages are served.
func (s *Service) UseChanges(changes *change.Service, queue *jobs.Queue) {
	s.edits = edits{changes: changes, queue: queue}
}

// UseJobs lets queue work out what a page asks for, and keep it until something
// is written, see library.Service.UseJobs.
func (s *Service) UseJobs(queue *jobs.Queue, beat func() (int64, error)) {
	s.cache = cache{queue: queue, beat: beat}
}

// UseTags hands over the rules of the tags in use.
func (s *Service) UseTags(used settings.Tags) { s.tags = used }
