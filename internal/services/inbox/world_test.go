package inbox

import (
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// newService is a service with a planner of its own, as cmd/kontor wires them.
func newService(folders files.Folders, mb *musicbrainz.Client, lyrics prepare.Lyrics, changes *change.Service, matches *repos.Matches, albums *repos.Albums, rules prepare.Rules, queue *jobs.Queue) *Service {
	prep := prepare.New(folders, mb, lyrics, changes, albums, rules)
	return New(prep, folders, changes, matches, albums, rules, queue)
}
