package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/notify"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/settings"
)

// firstMeasure is how long the first copy of the day may take before the disks
// are measured without it: else a copy not made yet would be warned about.
const firstMeasure = 10 * time.Minute

// reportLook is how often it is looked whether the report is due.
const reportLook = time.Minute

// wireHealth wires what tells whether all is well. What other services know
// comes in as their functions.
func (a *app) wireHealth(d *sql.DB, dir string, past *history.Service) *health.Service {
	set := a.set
	var second func() (time.Time, error)
	if set.DatabaseCopy != "" {
		second = func() (time.Time, error) { return db.Newest(set.DatabaseCopy) }
	}
	var send func(context.Context, string, string) error
	// newWatch has told of an address that is none.
	if client, err := notify.New(os.Getenv(notifyEnv), nil); err == nil {
		send = sendReport(client)
	}
	out := health.New(health.Parts{
		Every: set.Report, Send: send,
		Store: repos.NewHealth(d), Places: placesOf(dir, set, a.libraries), Libraries: a.books.Names(), Outside: outsideOf(set),
		From: health.Sources{
			Shut: func(library string) (model.Shut, error) {
				if library == model.MusicLibrary {
					return a.library.Shut()
				}
				return a.books.Shut(library)
			},
			Damaged:  repos.NewAlbums(d).Damaged,
			Trash:    a.trashSize,
			NotOver:  past.NotOver,
			Failed:   past.Failed,
			Backup:   func() (time.Time, error) { return db.Newest(a.backups) },
			Copy:     second,
			Happened: past.Happened,
			Waiting:  []func() (model.Count, error){a.inbox.Waiting, a.books.Waiting},
			Block:    a.musicBlock,
			Scan: func() (bool, string) {
				scan := a.library.Progress()
				return scan.Running, scan.Err
			},
			LanesShut: a.inbox.Shut,
			Unmoved:   a.inbox.Failing,
			BookGaps:  a.care.Gaps,
			BookHalts: a.books.Halts,
			Failing:   a.books.Failing,
		},
	})
	for _, queue := range a.queues() {
		queue.OnFail(out.JobFailed)
	}
	return out
}

// musicBlock is inbox.Halt in the words of health.
func (a *app) musicBlock() (health.Block, string, error) {
	block, why, err := a.inbox.Halt()
	switch block {
	case "":
		return health.BlockNone, "", err
	case inbox.BlockShut, inbox.BlockLane:
		return health.BlockFolders, why, err
	}
	return health.BlockOther, why, err
}

// trashSize is what the page of the trash counts, added up.
func (a *app) trashSize(ctx context.Context, library string) (int64, int, error) {
	found, shut, err := a.libraries[library].Trash(ctx)
	// Not made yet. Of a new, empty library Kontor never put anything there; a
	// known one that is away is another error.
	if errors.Is(err, change.ErrNoTrash) || errors.Is(err, change.ErrNewLibrary) {
		return 0, 0, nil
	}

	var size int64
	for _, bytes := range found {
		size += bytes
	}
	return size, len(shut), err
}

// sendReport is notify.Send, taking a message that may have come as sent, as
// that of new releases is: sending it again would not end.
func sendReport(client *notify.Client) func(context.Context, string, string) error {
	return func(ctx context.Context, title, text string) error {
		err := client.Send(ctx, title, text)
		if errors.Is(err, notify.ErrUnsure) {
			slog.Warn("send the report", "err", err)
			return nil
		}
		return err
	}
}

// report sends the report when it is due, also while read-only.
func (a *app) report(ctx context.Context) {
	tick := time.NewTicker(reportLook)
	defer tick.Stop()
	for ctx.Err() == nil {
		done := a.chores.begin(model.ChoreReport)
		err := a.health.Tell(ctx)
		done()
		if err != nil && ctx.Err() == nil {
			slog.Warn("send the report", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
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
		{Kind: health.KindInbox, Path: music[model.RootInbox], Away: func() bool {
			return errors.Is(libraries[model.MusicLibrary].PresentInbox(), change.ErrInbox)
		}},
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
		unmarked := func() bool { return db.Unmarked(filepath.Join(dir, backupDir), set.DatabaseCopy) }
		out = append(out, health.Place{Kind: health.KindCopy, Path: set.DatabaseCopy, Away: unmarked})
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
	add(set.Discover, model.ServiceListenBrainz)
	add((set.Genres || set.Discover) && os.Getenv(lastfmKeyEnv) != "", model.ServiceLastfm)
	add((set.Fingerprint || set.CheckSound) && os.Getenv(acoustidKeyEnv) != "" && os.Getenv(acoustidUserEnv) != "", model.ServiceAcoustID)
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
		done := a.chores.begin(model.ChoreMeasure)
		err := a.health.Measure(ctx)
		done()
		if err != nil && ctx.Err() == nil {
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
