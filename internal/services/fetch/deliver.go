package fetch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"kontor/internal/checks"
	"kontor/internal/drivers/plugin"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

const (
	// maxSame is how many folders of one name the inbox gets, " (2)" on.
	maxSame = 20
	// maxAddress is how long an address may be. Those of a sign-in are long.
	maxAddress = 2000
)

var errNoFiles = errors.New("there is nothing to hand over")

// stagedPlace is the folder of a download below the staging folder.
func (s *Service) stagedPlace(id int64) model.Place {
	return model.Place{Root: model.RootStaging, Rel: s.staging.Name(id)}
}

// check reads what a plugin left and says what is wrong with it (P-05).
func (s *Service) check(ctx context.Context, id int64, expected int) ([]model.Flaw, error) {
	// Before anything is read: a link could lead anywhere.
	if err := s.staging.Plain(id); errors.Is(err, plugin.ErrOdd) {
		name := strings.TrimPrefix(err.Error(), plugin.ErrOdd.Error()+": ")
		return []model.Flaw{{Kind: model.FlawOdd, File: short(name)}}, nil
	} else if err != nil {
		return nil, err
	}

	folder, err := scan.Folder(s.staged, s.stagedPlace(id))
	// A file that cannot be read is a flaw, anything else an error.
	broken := func(t model.Track) bool { return t.Problem != "" }
	if err != nil && !slices.ContainsFunc(folder.Tracks, broken) {
		return nil, err
	}
	damaged, err := scan.Damaged(ctx, s.staged, s.stagedPlace(id))
	if err != nil {
		return nil, err
	}
	return checks.Delivery(folder, damaged, expected), nil
}

// handOver copies a download into the inbox folder auto, notes where it came
// from and removes it from staging. It returns the folder.
func (s *Service) handOver(d model.Download) (string, error) {
	// Once more: a process the plugin left may have written since.
	if err := s.staging.Plain(d.ID); err != nil {
		return "", err
	}
	names, err := scan.Names(s.staged, s.stagedPlace(d.ID))
	if err != nil {
		return "", err
	}
	// Hidden files stay out, but no music is left out unsaid.
	names = slices.DeleteFunc(names, func(name string) bool {
		return strings.HasPrefix(path.Base(name), ".") && !scan.Music(name)
	})
	if !slices.ContainsFunc(names, scan.Music) {
		return "", errNoFiles
	}

	name, err := s.receive(d, names)
	if err != nil {
		return "", err
	}
	// The folder is in the inbox: what fails now only leaves a trace.
	if err := s.matches.SetSource(name, d.Note.Source); err != nil {
		slog.Error("store the source of a download", "id", d.ID, "err", err)
	}
	s.drop(d.ID)
	return model.LaneAuto + "/" + name, nil
}

// receive puts the files into a folder whose name is still free.
func (s *Service) receive(d model.Download, names []string) (string, error) {
	fill := func(put change.Put) error {
		for _, rel := range names {
			if err := s.copyFile(d.ID, rel, put); err != nil {
				return err
			}
		}
		return nil
	}

	var err error
	for n := 1; n <= maxSame; n++ {
		end := ""
		if n > 1 {
			end = fmt.Sprintf(" (%d)", n)
		}
		name := s.folderName(d, end)
		err = s.changes.Receive(model.Place{Root: model.RootInbox, Rel: model.LaneAuto + "/" + name}, fill)
		if errors.Is(err, change.ErrOccupied) || errors.Is(err, change.ErrUsed) {
			continue
		}
		return name, err
	}
	return "", err
}

func (s *Service) copyFile(id int64, rel string, put change.Put) error {
	file, err := s.staging.Open(id, rel)
	if err != nil {
		return err
	}
	defer file.Close()
	return put(rel, file)
}

// folderName is "<Artist> - <Title>" by the replacements of the paths. The
// parts are foreign: no control characters, and no dot in front, which
// would hide the folder from every scan.
func (s *Service) folderName(d model.Download, end string) string {
	clean := func(part string) string {
		part = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, part)
		return strings.TrimLeft(strings.TrimSpace(part), ". ")
	}
	artist, title := clean(d.Artist), clean(d.Title)
	if artist == "" && title == "" {
		artist, title = "Download", s.staging.Name(d.ID)
	}
	return s.name(artist, title, end)
}

// address keeps an address of http or https alone, "" else.
func address(text string) string {
	found, err := url.Parse(text)
	if err != nil || len(text) > maxAddress || found.Host == "" || found.User != nil {
		return ""
	}
	if found.Scheme != "http" && found.Scheme != "https" {
		return ""
	}
	return found.String()
}

// Hand gives a held download to the inbox although it failed the check.
// Only plain files go.
func (s *Service) Hand(id int64) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	d, err := s.downloads.Get(id)
	if err != nil {
		return err
	}
	if !canHand(d) || s.staging.Plain(id) != nil {
		return ErrNotNow
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	moved, err := s.downloads.Move(id, model.DownloadRunning, model.DownloadHeld)
	if err != nil || !moved {
		return errors.Join(err, ErrNotNow)
	}
	s.running[id] = nil
	// No lane: it asks no plugin.
	s.start(func(context.Context) {
		defer func() {
			s.mu.Lock()
			delete(s.running, id)
			s.mu.Unlock()
		}()
		s.handHeld(d)
	})
	return nil
}

func (s *Service) handHeld(d model.Download) {
	folder, err := s.handOver(d)
	d.State, d.Folder, d.Ended = model.DownloadDone, folder, time.Now()
	if err != nil {
		slog.Error("hand a download to the inbox", "id", d.ID, "err", err)
		d.State = model.DownloadHeld
		d.Note.Reasons = append(d.Note.Reasons, model.Flaw{Kind: model.FlawHandover, Text: short(err.Error())})
	}
	if err := s.downloads.Update(d); err != nil {
		slog.Error("store a download", "id", d.ID, "err", err)
	}
}

// canHand says whether the files of a held download may go to the inbox as
// they are.
func canHand(d model.Download) bool {
	odd := func(f model.Flaw) bool { return f.Kind == model.FlawOdd || f.Kind == model.FlawNone }
	return d.State == model.DownloadHeld && !slices.ContainsFunc(d.Note.Reasons, odd)
}
