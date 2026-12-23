package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/settings"
)

// newBooks wires what reads the libraries of audiobooks. It touches no folder.
func newBooks(d *sql.DB, set settings.Settings) *books.Service {
	var libraries []books.Library
	for _, library := range set.Libraries {
		libraries = append(libraries, books.Library{Name: library.Name, Folders: files.Folders(set.FoldersOf(library)),
			Books: repos.NewBooks(d, library.Name), Marks: repos.NewMark(d).Of(library.Name)})
	}
	out := books.New(libraries)
	if len(libraries) == 0 {
		return out
	}

	reader, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("reading audiobooks without their chapters", "err", err)
		return out
	}
	out.UseChapters(reader)
	return out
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
	for _, library := range a.books.Names() {
		result, err := a.scanBooks(ctx, library)
		fmt.Fprintf(out, "%s: %d books, %d read, %d gone\n", library, result.Books, result.Read, result.Gone)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
