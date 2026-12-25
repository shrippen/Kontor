package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"

	"kontor/internal/drivers/audible"
	"kontor/internal/drivers/audnexus"
	"kontor/internal/drivers/coverart"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
)

// bookQueues hold what is asked for of the audiobooks; none waits for another.
type bookQueues struct {
	joins *jobs.Queue // joining and storing
	asks  *jobs.Queue // what Audible and MusicBrainz are asked
	fixes *jobs.Queue // what is put right in the libraries
	looks *jobs.Queue // what lies around the books; it only reads
}

func newBookQueues() bookQueues { return bookQueues{jobs.New(), jobs.New(), jobs.New(), jobs.New()} }

// newBooks wires what reads the libraries of audiobooks. It touches no folder.
func newBooks(d *sql.DB, dir string, set settings.Settings, rules map[string]*paths.Rules, changes change.Libraries, queues bookQueues, mb books.MusicBrainz) *books.Service {
	var libraries []books.Library
	for _, library := range set.Libraries {
		libraries = append(libraries, books.Library{Name: library.Name, Folders: bookFolders(dir, set, library),
			Books: repos.NewBooks(d, library.Name), Marks: repos.NewMark(d).Of(library.Name),
			Inbox: library.Inbox(), Paths: rules[library.Name], Changes: changes[library.Name], Shop: library.Shop()})
	}
	out := books.New(libraries)
	if set.Backup != "" && len(libraries) > 0 {
		out.UseOriginals(repos.NewOriginals(d), libraries[0].Folders) // all have the same
	}
	in := books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: queues.joins, Fixes: queues.fixes, Looks: queues.looks, Quiet: set.QuietFor,
		Asks: queues.asks, Audible: audible.New(nil), Covers: coverart.New(nil, version), Audnexus: audnexus.New(nil), MusicBrainz: mb}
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
		out = append(out, library.Inbox())
	}
	return out
}

// scanBooks reads one library of audiobooks; only the look at its folders
// waits for a change, and lets none begin.
func (a *app) scanBooks(ctx context.Context, library string) (books.Result, error) {
	result, err := a.books.Scan(ctx, library, a.changes.Still)
	if err != nil {
		return result, fmt.Errorf("library %q: %w", library, err)
	}
	return result, nil
}

// scanAll is kontor scan: the music, then the audiobooks. One that fails does
// not keep the others from being read.
func (a *app) scanAll(ctx context.Context, out io.Writer) error {
	music, err := a.scan(ctx)
	fmt.Fprintf(out, "%d albums, %d read, %d gone\n", music.Albums, music.Read, music.Gone)
	errs := []error{err}
	if err == nil {
		errs = append(errs, tellShut(out, a.library.Shut))
	}
	for _, library := range a.books.Names() {
		result, err := a.scanBooks(ctx, library)
		fmt.Fprintf(out, "%s: %d books, %d read, %d gone\n", oneLine(library), result.Books, result.Read, result.Gone)
		errs = append(errs, err)
		if err == nil {
			errs = append(errs, tellShut(out, func() (model.Shut, error) { return a.books.Shut(library) }))
		}
	}
	return errors.Join(errs...)
}

// tellShut names the folders a scan that ended well had no right to look into.
func tellShut(out io.Writer, of func() (model.Shut, error)) error {
	shut, err := of()
	for _, folder := range shut {
		_, now := fmt.Fprintf(out, "  not read, no right to look into: %s\n", oneLine(folder))
		err = errors.Join(err, now)
	}
	return err
}
