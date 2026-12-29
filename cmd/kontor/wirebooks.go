package main

// The wiring of the audiobooks.

import (
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/originals"
	"kontor/internal/services/volumes"
	"kontor/internal/settings"
)

// wireBooks wires the audiobooks: their service, queues and rescans.
func wireBooks(d *sql.DB, dir string, set settings.Settings, rules map[string]*paths.Rules, libraries change.Libraries, mb *musicbrainz.Client, shop *audible.Client) (*books.Service, *originals.Service, bookQueues, map[string]chan struct{}) {
	queues := newBookQueues()
	shelf := newBooks(d, dir, set, rules, libraries, queues, mb, shop)
	backup := newOriginals(d, dir, set, shelf, queues)
	due := followBooks(libraries)
	// The check of the originals orders the scan a change has not rung for.
	backup.UseRescan(func(library string) { ring(due[library]) })
	return shelf, backup, queues, due
}

// newLibraries wires a service for each library besides the music; all lock in
// the trash of the music, as they share its inbox. It touches no folder: one
// that is not there fails only what is asked of it.
func newLibraries(d *sql.DB, dir string, set settings.Settings, mode apply.Mode, music *change.Service) change.Libraries {
	out := change.Libraries{model.MusicLibrary: music}
	for _, library := range set.Libraries {
		folders := bookFolders(dir, set, library)
		writer := newWriter(folders, mode)
		writer.LockIn(set.Folders()[model.RootTrash])
		writer.DropTwins()
		writer.KeepLanes(booksOf(set))
		changes := change.New(repos.NewChanges(d).Of(library.Name), repos.NewMark(d).Of(library.Name), writer, folders)
		changes.Require(music)
		out[library.Name] = changes
	}
	return out
}

// newBooks wires what reads the libraries of audiobooks. It touches no folder.
func newBooks(d *sql.DB, dir string, set settings.Settings, rules map[string]*paths.Rules, changes change.Libraries, queues bookQueues, mb books.MusicBrainz, shop *audible.Client) *books.Service {
	var libraries []books.Library
	for _, library := range set.Libraries {
		libraries = append(libraries, books.Library{Name: library.Name, Folders: bookFolders(dir, set, library),
			Books: repos.NewBooks(d, library.Name), Marks: repos.NewMark(d).Of(library.Name),
			Inbox: library.Inbox(), Paths: rules[library.Name], Changes: changes[library.Name], Shop: library.Shop()})
	}
	out := books.New(libraries)
	in := books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: queues.joins, Fixes: queues.fixes, Looks: queues.looks, Quiet: set.QuietFor,
		Asks: queues.asks, Audible: shop, Covers: coverart.New(nil, version), Audnexus: audnexus.New(nil), MusicBrainz: mb}
	if len(libraries) > 0 {
		program, err := ffmpeg.New(ffmpeg.Program)
		if err != nil {
			slog.Warn("reading audiobooks without their chapters, and joining none", "err", err)
		} else {
			out.UseChapters(program)
			in.Joiner = program
		}
	}
	out.UseInbox(in)
	return out
}

// wireVolumes wires what tells the missing volumes of series, with a queue of
// its own: it also runs while read-only, and behind no other ask.
func (a *app) wireVolumes(d *sql.DB, shop *audible.Client) {
	a.volumeAsks = jobs.New()
	libraries := map[string]volumes.Library{}
	for _, library := range a.set.Libraries {
		libraries[library.Name] = volumes.Library{Books: repos.NewBooks(d, library.Name), Shop: library.Shop()}
		a.outside.use(model.ServiceAudible, "")
	}
	a.volumes = volumes.New(volumes.Parts{Store: repos.NewVolumes(d), Libraries: libraries,
		Waiting: repos.NewWaitingBooks(d), Catalogue: shop, Queue: a.volumeAsks})
}

// newOriginals wires what reads and moves the originals of the audiobooks. It
// has to come after newBooks, which hands the books their inbox.
func newOriginals(d *sql.DB, dir string, set settings.Settings, shelf *books.Service, queues bookQueues) *originals.Service {
	out := originals.New(shelf)
	out.Resume()
	names := shelf.Names()
	if len(names) == 0 {
		return out
	}
	if set.Backup != "" {
		out.UseOriginals(repos.NewOriginals(d), shelf.Library(names[0]).Folders) // all have the same
		out.AskApart(func() error { return set.CheckBackup(dir) })
	}
	var decoder originals.Decoder                               // none: backup is read, nothing checked
	if program, err := ffmpeg.New(ffmpeg.Program); err == nil { // newBooks has told
		decoder = program
	}
	out.UseDecoder(decoder, queues.checks)
	return out
}

// bookFolders are the folders of a library of audiobooks, with the one its
// m4b files are joined in and that of the originals, if there is one.
func bookFolders(dir string, set settings.Settings, library settings.Library) files.Folders {
	folders := files.Folders(set.FoldersOf(library))
	folders[model.RootWork] = filepath.Join(dir, workDir)
	if set.Backup != "" {
		folders[model.RootBackup] = filepath.Clean(set.Backup)
	}
	return folders
}

// booksOf are the folders of the inbox for audiobooks.
func booksOf(set settings.Settings) []string {
	var out []string
	for _, library := range set.Libraries {
		out = append(out, library.Inbox(), library.PreviewInbox())
	}
	return out
}

// followBooks has a library of audiobooks read again after each of its
// changes: a book that came in or was taken back is on the shelf at once.
func followBooks(libraries change.Libraries) map[string]chan struct{} {
	out := map[string]chan struct{}{}
	for name, changes := range libraries {
		if name == model.MusicLibrary {
			continue
		}
		wake := make(chan struct{}, 1)
		out[name] = wake
		changes.OnApplied(func([]string) { ring(wake) })
	}
	return out
}

// readBookRules reads the rules of each library of audiobooks, by its name.
func readBookRules(set settings.Settings) (map[string]*paths.Rules, error) {
	out := map[string]*paths.Rules{}
	for _, library := range set.Libraries {
		rules, err := paths.NewBooks(library.Paths)
		if err != nil {
			return nil, fmt.Errorf("library %q: %w", library.Name, err)
		}
		out[library.Name] = rules
	}
	return out, nil
}
