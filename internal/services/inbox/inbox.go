// Package inbox takes folders from the inbox into the library.
package inbox

import (
	"sync"
	"sync/atomic"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// Service previews imports.
type Service struct {
	prep      *prepare.Planner // plans what an import would do
	folders   files.Folders
	changes   *change.Service
	matches   *repos.Matches
	albums    *repos.Albums // the catalogue: what the library holds already (E-10)
	rules     prepare.Rules
	queue     *jobs.Queue                // where the owner's requests wait
	onHit     func(model.Hit) error      // nil: hits are told to no one
	onPass    func() (done func())       // nil: nobody asks, see OnPass
	storing   sync.Mutex                 // one import at a time, whoever asks
	lanes     atomic.Pointer[model.Shut] // see Shut
	stalled   atomic.Pointer[stall]      // see Stalled
	importing atomic.Pointer[string]     // see imported
	misses    misses                     // the folders whose search failed
	bootlegs  bootlegs                   // what the files in bootleg say
	misread   misread                    // the folders whose cover could not be read
	orders    orders                     // what one order for all still has to store
	fulls     atomic.Int64               // see Fulls
	dropped   sync.Map                   // folders whose kept ask was not done, see replaced
	player    files.Converting           // nil: what browsers cannot play is not heard
}

// New returns the service.
func New(prep *prepare.Planner, folders files.Folders, changes *change.Service, matches *repos.Matches, albums *repos.Albums, rules prepare.Rules, queue *jobs.Queue) *Service {
	s := &Service{prep: prep, folders: folders, changes: changes, matches: matches, albums: albums, rules: rules, queue: queue}
	s.resumes()
	return s
}
