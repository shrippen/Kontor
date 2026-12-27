package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/settings"
)

// firstMeasure is how long the first copy of the day may take before the disks
// are measured without it: else a copy not made yet would be warned about.
const firstMeasure = 10 * time.Minute

// wireHealth wires what tells whether all is well. What other services know
// comes in as their functions.
func (a *app) wireHealth(d *sql.DB, dir string, past *history.Service) *health.Service {
	set := a.set
	var second func() (time.Time, error)
	if set.DatabaseCopy != "" {
		second = func() (time.Time, error) { return db.Newest(set.DatabaseCopy) }
	}
	out := health.New(health.Parts{
		Store: repos.NewHealth(d), Places: placesOf(dir, set, a.libraries), Libraries: a.books.Names(), Outside: outsideOf(set),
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

// placesOf are the folders Kontor works in, those of the music first. A library
// has a mark, which its empty mount point lacks.
func placesOf(dir string, set settings.Settings, libraries change.Libraries) []health.Place {
	away := func(library string) func() bool {
		return func() bool { return errors.Is(libraries[library].Present(), change.ErrLibrary) }
	}
	music, gone := set.Folders(), away(model.MusicLibrary)
	out := []health.Place{
		{Kind: health.KindLibrary, Path: music[model.RootLibrary], Away: gone},
		{Kind: health.KindInbox, Path: music[model.RootInbox]},
		{Kind: health.KindTrash, Path: music[model.RootTrash], Away: gone},
	}
	for _, library := range set.Libraries {
		folders, gone := set.FoldersOf(library), away(library.Name)
		out = append(out, health.Place{Kind: health.KindLibrary, Library: library.Name, Path: folders[model.RootLibrary], Away: gone},
			health.Place{Kind: health.KindTrash, Library: library.Name, Path: folders[model.RootTrash], Away: gone})
	}
	if set.Backup != "" {
		out = append(out, health.Place{Kind: health.KindBackup, Path: set.Backup})
	}
	if set.DatabaseCopy != "" {
		out = append(out, health.Place{Kind: health.KindCopy, Path: set.DatabaseCopy})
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

// beginOf is how requests to an address of the settings begin, "home.lan/music/";
// "" for none.
func beginOf(address string) string {
	link, err := url.Parse(address)
	if err != nil || link.Host == "" {
		return ""
	}
	return link.Host + strings.TrimSuffix(link.Path, "/") + "/"
}

// measure looks at the disks for the page on health, after each look of the
// backup, so that its age is that of now. It waits for that no longer than
// firstMeasure, then backupLook: the disk of the second copy may hang.
func (a *app) measure(ctx context.Context) {
	for wait := firstMeasure; ; wait = backupLook + firstMeasure {
		select {
		case <-ctx.Done():
			return
		case <-a.backedUp:
		case <-time.After(wait):
		}
		if err := a.health.Measure(ctx); err != nil && ctx.Err() == nil {
			slog.Error("measure for the page on health", "err", err)
		}
	}
}

// noteScan keeps how a scan ended; one cut short says nothing.
func (a *app) noteScan(ctx context.Context, scan model.HealthScan, err error) {
	if ctx.Err() != nil {
		return
	}
	a.health.Scanned(scan, err)
}
