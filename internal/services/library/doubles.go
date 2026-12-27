package library

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/model"
)

// Printer takes the sound of the start of a file as numbers, and tells how
// long the file plays; none for one that cannot be decoded.
type Printer interface {
	Raw(ctx context.Context, file string) ([]uint32, time.Duration, error)
}

// UsePrinter lets the server look for the same recording in several files
// (Z-06). Call it before the pages are served.
func (s *Service) UsePrinter(printer Printer) { s.printer = printer }

// UseRatings lets the search for double albums see the ratings players keep
// in MP3 files, which are no tags. Call it before the pages are served.
func (s *Service) UseRatings(rated func(path string) (bool, error)) { s.rated = rated }

// PrintSound takes the print of each audio file that is new or changed since
// it was taken, one after the other. It only reads, and nothing leaves the
// machine. Stopped by ctx, the next run goes on from there.
func (s *Service) PrintSound(ctx context.Context) (printed int, err error) {
	if s.printer == nil {
		return 0, nil
	}
	if err := s.identify(); err != nil {
		return 0, err
	}
	files, err := s.albums.Unprinted()
	if err != nil {
		return 0, err
	}
	for _, file := range files {
		if ctx.Err() != nil {
			return printed, ctx.Err()
		}
		path, err := s.folders.Abs(model.Place{Root: model.RootLibrary, Rel: file.Folder + "/" + file.Name})
		if err != nil {
			return printed, err
		}
		items, length, err := s.printer.Raw(ctx, path)
		switch {
		case ctx.Err() != nil:
			return printed, ctx.Err()
		case errors.Is(err, fpcalc.ErrMissing), errors.Is(err, fpcalc.ErrStopped):
			return printed, err
		case err != nil:
			slog.Warn("take the fingerprint", "folder", file.Folder, "file", file.Name, "err", err)
			continue
		}
		if err := s.albums.SetPrint(file, length, items); err != nil {
			return printed, err
		}
		printed++
	}
	return printed, nil
}

// FindDoubles compares all prints and keeps the groups that sound the same.
func (s *Service) FindDoubles() (int, error) {
	doubler := checks.NewDoubler()
	if err := s.albums.EachPrint(doubler.Add); err != nil {
		return 0, err
	}
	groups := doubler.Groups()
	return len(groups), s.albums.SetDoubles(groups)
}

// Doubles is what the page of the same recordings shows.
type Doubles struct {
	Groups     []model.DoubleGroup
	Total      int // groups of the list in all
	Hidden     int // groups the owner hid
	Printed    int // files with a print, of Files
	Files      int
	CanCompare bool // there is fpcalc
}

// Doubles returns a page of the groups of a list.
func (s *Service) Doubles(list model.DoubleList, offset, limit int) (Doubles, error) {
	out := Doubles{CanCompare: s.printer != nil}
	var err error
	if out.Printed, out.Files, err = s.albums.Printed(); err != nil {
		return out, err
	}
	if out.Hidden, err = s.albums.CountDoubles(model.HiddenDoubles); err != nil {
		return out, err
	}
	if out.Groups, out.Total, err = s.albums.Doubles(list, offset, limit); err != nil {
		return out, err
	}
	for i := range out.Groups {
		out.Groups[i].Sampler = checks.OnSampler(out.Groups[i].Tracks)
	}
	return out, nil
}

// HideDoubles keeps a group off the page for good.
func (s *Service) HideDoubles(key string) error { return s.albums.HideDouble(key) }

// ShowDoubles puts a hidden group back on the page.
func (s *Service) ShowDoubles(key string) error { return s.albums.ShowDouble(key) }
