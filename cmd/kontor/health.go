package main

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/settings"
)

// wireHealth wires what tells whether all is well. What other services know
// comes in as their functions.
func (a *app) wireHealth(d *sql.DB, dir string, past *history.Service) *health.Service {
	set := a.set
	var second func() (time.Time, error)
	if set.DatabaseCopy != "" {
		second = func() (time.Time, error) { return db.Newest(set.DatabaseCopy) }
	}
	out := health.New(health.Parts{
		Store: repos.NewHealth(d), Places: placesOf(dir, set), Libraries: a.books.Names(), Outside: outsideOf(set),
		From: health.Sources{
			Shut: func(library string) (model.Shut, error) {
				if library == model.MusicLibrary {
					return a.library.Shut()
				}
				return a.books.Shut(library)
			},
			Damaged: repos.NewAlbums(d).Damaged,
			NotOver: past.NotOver,
			Failed:  past.Failed,
			Backup:  func() (time.Time, error) { return db.Newest(a.backups) },
			Copy:    second,
		},
	})
	for _, queue := range a.queues() {
		queue.OnFail(out.JobFailed)
	}
	return out
}

// placesOf are the folders Kontor works in, those of the music first.
func placesOf(dir string, set settings.Settings) []health.Place {
	music := set.Folders()
	out := []health.Place{
		{Kind: health.KindLibrary, Path: music[model.RootLibrary]},
		{Kind: health.KindInbox, Path: music[model.RootInbox]},
		{Kind: health.KindTrash, Path: music[model.RootTrash]},
	}
	for _, library := range set.Libraries {
		folders := set.FoldersOf(library)
		out = append(out, health.Place{Kind: health.KindLibrary, Library: library.Name, Path: folders[model.RootLibrary]},
			health.Place{Kind: health.KindTrash, Library: library.Name, Path: folders[model.RootTrash]})
	}
	if set.Backup != "" {
		out = append(out, health.Place{Kind: health.KindBackup, Path: set.Backup})
	}
	return append(out, health.Place{Kind: health.KindConfig, Path: dir})
}

// outsideOf are the services Kontor is set up to ask.
func outsideOf(set settings.Settings) []model.OutsideService {
	out := []model.OutsideService{model.ServiceMusicBrainz, model.ServiceCoverArt, model.ServiceDeezer}
	add := func(is bool, name model.OutsideService) {
		if is {
			out = append(out, name)
		}
	}
	add(len(set.LyricsSources) > 0, model.ServiceLyrics)
	add(set.Genres && os.Getenv(lastfmKeyEnv) != "", model.ServiceLastfm)
	add(set.Fingerprint && os.Getenv(acoustidKeyEnv) != "" && os.Getenv(acoustidUserEnv) != "", model.ServiceAcoustID)
	add(os.Getenv(discogsEnv) != "", model.ServiceDiscogs)
	add(len(set.Libraries) > 0, model.ServiceAudible)
	add(newNavidrome(set) != nil, model.ServiceNavidrome)
	add(os.Getenv(notifyEnv) != "", model.ServiceNotify)
	return out
}

// hostOf is the host and port of an address of the settings, "" for none.
func hostOf(address string) string {
	link, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return link.Host
}

// measure looks at the disks for the page on health.
func (a *app) measure(ctx context.Context) error {
	err := a.health.Measure(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// noteScan keeps how a scan ended; one cut short says nothing.
func (a *app) noteScan(ctx context.Context, scan model.HealthScan, err error) {
	if ctx.Err() != nil {
		return
	}
	a.health.Scanned(scan, err)
}
