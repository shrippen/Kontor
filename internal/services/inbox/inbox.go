// Package inbox takes folders from the inbox into the library.
package inbox

import (
	"sync"
	"sync/atomic"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Service previews imports.
type Service struct {
	folders   files.Folders
	mb        *musicbrainz.Client
	lyrics    Lyrics  // nil: no lyrics are asked for
	meter     Meter   // nil: no loudness tags
	tempo     Tempo   // nil: no BPM
	keys      Keys    // nil: no key
	genres    Genres  // nil: no genres are asked for
	prints    *prints // nil: no fingerprints are taken
	memory    memory  // what mb, lyrics, genres and fingerprints answered (Remember)
	changes   *change.Service
	matches   *repos.Matches
	albums    *repos.Albums // the catalogue: what the library holds already (E-10)
	rules     Rules
	queue     *jobs.Queue                // where the owner's requests wait
	onHit     func(model.Hit) error      // nil: hits are told to no one
	storing   sync.Mutex                 // one import at a time, whoever asks
	lanes     atomic.Pointer[model.Shut] // see Shut
	refused   atomic.Pointer[refusal]    // see Refused
	stalled   atomic.Pointer[stall]      // see Stalled
	checked   atomic.Bool                // the library could be written once since the start
	importing atomic.Pointer[string]     // see imported
	misses    misses                     // the folders whose search failed
	bootlegs  bootlegs                   // what the files in bootleg say
	misread   misread                    // the folders whose cover could not be read
	orders    orders                     // what one order for all still has to store
	fulls     atomic.Int64               // see Fulls
}

// New returns the service.
func New(folders files.Folders, mb *musicbrainz.Client, lyrics Lyrics, changes *change.Service, matches *repos.Matches, albums *repos.Albums, rules Rules, queue *jobs.Queue) *Service {
	return &Service{folders: folders, mb: mb, lyrics: lyrics, changes: changes, matches: matches, albums: albums, rules: rules, queue: queue}
}
