package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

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
