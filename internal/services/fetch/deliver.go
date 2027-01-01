package fetch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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

var (
	errNoFiles = errors.New("there is nothing to hand over")
	errCut     = errors.New("stopped before the files were in the inbox")
)

// stagedPlace is a folder of a download, by its name in the staging folder.
func stagedPlace(name string) model.Place {
	return model.Place{Root: model.RootStaging, Rel: name}
}

// check reads what a plugin left and says what is wrong with it (P-05).
func (s *Service) check(ctx context.Context, name string, expected int) ([]model.Flaw, error) {
	// Before anything is read: a link could lead anywhere.
	if err := s.staging.Plain(name); errors.Is(err, plugin.ErrOdd) {
		file := strings.TrimPrefix(err.Error(), plugin.ErrOdd.Error()+": ")
		return []model.Flaw{{Kind: model.FlawOdd, File: short(file)}}, nil
	} else if err != nil {
		return nil, err
	}

	folder, err := scan.Folder(s.staged, stagedPlace(name))
	// A file that cannot be read is a flaw, anything else an error.
	broken := func(t model.Track) bool { return t.Problem != "" }
	if err != nil && !slices.ContainsFunc(folder.Tracks, broken) {
		return nil, err
	}
	damaged, err := scan.Damaged(ctx, s.staged, stagedPlace(name))
	if err != nil {
		return nil, err
	}
	return checks.Delivery(folder, damaged, expected), nil
}

// handOver copies a download into the inbox folder auto, notes where it came
// from and removes it from staging. It returns the folder.
func (s *Service) handOver(d model.Download) (string, error) {
	// Once more: a process the plugin left may have written since.
	if err := s.staging.Plain(s.staging.Name(d.ID)); err != nil {
		return "", err
	}
	names, err := s.toHand(d.ID)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(names, scan.Music) {
		return "", errNoFiles
	}

	name, err := s.receive(d, names)
	if err != nil {
		return "", err
	}
	s.landed(d, name)
	return model.LaneAuto + "/" + name, nil
}

// toHand lists the kept files of a download that go to the inbox. Hidden
// ones stay out, but no music is left out unsaid.
func (s *Service) toHand(id int64) ([]string, error) {
	names, err := scan.Names(s.staged, stagedPlace(s.staging.Name(id)))
	return slices.DeleteFunc(names, func(name string) bool {
		return strings.HasPrefix(path.Base(name), ".") && !scan.Music(name)
	}), err
}

// landed ends a handover once the folder is in the inbox: what fails now
// only leaves a trace.
func (s *Service) landed(d model.Download, name string) {
	if d.Note.Source != "" {
		if err := s.matches.SetSource(name, d.Note.Source); err != nil {
			slog.Error("store the source of a download", "id", d.ID, "err", err)
		}
	}
	s.drop(d.ID)
}

// receive puts the files into a folder whose name is still free. The folder
// is noted before: after a crash settle looks there.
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
		d.Folder = model.LaneAuto + "/" + name
		if err := s.downloads.Update(d); err != nil {
			return "", err
		}
		err = s.changes.Receive(model.Place{Root: model.RootInbox, Rel: d.Folder}, fill)
		if errors.Is(err, change.ErrOccupied) || errors.Is(err, change.ErrUsed) {
			continue
		}
		return name, err
	}
	return "", err
}

func (s *Service) copyFile(id int64, rel string, put change.Put) error {
	file, err := s.staging.Open(s.staging.Name(id), rel)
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
		// After the mapping, which shows bytes that are no UTF-8 as "\ufffd".
		part = model.Visible(part)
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
	page := model.WebPage(text, maxAddress)
	if page == nil {
		return ""
	}
	return page.String()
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
	if !canHand(d) || s.staging.Plain(s.staging.Name(id)) != nil {
		return ErrNotNow
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settled {
		return ErrNotNow
	}
	moved, err := s.downloads.Move(id, model.DownloadRunning, model.DownloadHeld)
	if err != nil || !moved {
		return errors.Join(err, ErrNotNow)
	}
	mine := &working{}
	s.running[id], d.State = mine, model.DownloadRunning
	// No lane: it asks no plugin.
	s.beside.Start(func(context.Context) {
		defer func() {
			s.mu.Lock()
			s.leave(id, mine)
			s.mu.Unlock()
			// "Try again" after a failed handover was passed over until here.
			s.poke()
		}()
		s.handHeld(d)
	})
	return nil
}

func (s *Service) handHeld(d model.Download) {
	folder, err := s.handOver(d)
	d.State, d.Folder, d.Ended = model.DownloadDone, folder, time.Now()
	if err != nil {
		slog.Error("hand a download to the inbox", "id", d.ID, "err", logged(err, d.URL))
		d.State = model.DownloadHeld
		d.Note.Reasons = append(d.Note.Reasons, model.Flaw{Kind: model.FlawHandover, Text: stored(err, d.URL)})
	}
	if err := s.store(d); err != nil {
		slog.Error("store a download", "id", d.ID, "err", err)
	}
}

// store is Update at the end of a run: a done download needs its address no
// more, so a key in it goes. A failed or held one keeps it for a new try.
func (s *Service) store(d model.Download) error {
	if d.State == model.DownloadDone {
		forgetKeys(&d)
	}
	return s.downloads.Update(d)
}

// canHand says whether the files of a held download may go to the inbox as
// they are.
func canHand(d model.Download) bool { return d.State == model.DownloadHeld && handable(d.Note) }

// handable says whether what is held is music in plain files; what other
// plugins brought does not count.
func handable(note model.DownloadNote) bool {
	return !slices.ContainsFunc(note.Reasons, func(f model.Flaw) bool {
		return f.Plugin == note.Held && (f.Kind == model.FlawOdd || f.Kind == model.FlawNone)
	})
}

// settle looks at what ran when Kontor was stopped. A download whose folder
// is in the inbox is done. Files that failed the check stay held while the
// run goes on. Others that were kept were on their way: the owner decides.
func (s *Service) settle() error {
	all, err := s.downloads.All()
	if err != nil {
		return err
	}
	for _, d := range all {
		if d.State != model.DownloadRunning {
			continue
		}
		if err := s.staging.Mend(d.ID); err != nil {
			return err
		}
		kept, err := scan.Exists(s.staged, stagedPlace(s.staging.Name(d.ID)))
		if err != nil {
			return err
		}
		if d.Folder == "" && (!kept || blames(d.Note, d.Note.Held)) {
			continue
		}
		there := !kept // the files leave staging only after they arrived
		if kept && d.Folder != "" {
			if there, err = s.arrived(d); err != nil {
				slog.Error("look for a download in the inbox", "id", d.ID, "err", logged(err, d.URL))
			}
		}
		d.State, d.Ended = model.DownloadDone, time.Now()
		if there {
			s.landed(d, path.Base(d.Folder))
		} else {
			d.State, d.Folder = model.DownloadHeld, ""
			d.Note.Reasons = append(d.Note.Reasons, model.Flaw{Kind: model.FlawHandover, Plugin: d.Note.Held, Text: errCut.Error()})
		}
		if err := s.store(d); err != nil {
			return err
		}
	}
	// A key that stays must not keep the interrupted ones from going on.
	if err := s.shortenDone(); err != nil {
		slog.Error("cut the addresses of done downloads", "err", err)
	}
	return nil
}

// shortenDone cuts the addresses of downloads that were done before they
// were cut at once.
func (s *Service) shortenDone() error {
	all, err := s.downloads.All()
	if err != nil {
		return err
	}
	for _, d := range all {
		if d.State != model.DownloadDone || !hasKey(d.URL) {
			continue
		}
		forgetKeys(&d)
		if err := s.downloads.Shorten(d); err != nil {
			return err
		}
	}
	return nil
}

// arrived says whether the kept files of a download are in its inbox folder.
func (s *Service) arrived(d model.Download) (bool, error) {
	kept := stagedPlace(s.staging.Name(d.ID))
	to := model.Place{Root: model.RootInbox, Rel: d.Folder}
	if there, err := scan.Exists(s.folders, to); err != nil || !there {
		return false, err
	}

	// The folder may be another album's of that name.
	names, err := s.toHand(d.ID)
	if err != nil {
		return false, err
	}
	for _, name := range names {
		mine, err := scan.SumAt(s.staged, model.Place{Root: kept.Root, Rel: path.Join(kept.Rel, name)})
		if err != nil {
			return false, err
		}
		other, err := scan.SumAt(s.folders, model.Place{Root: to.Root, Rel: path.Join(to.Rel, name)})
		if errors.Is(err, fs.ErrNotExist) || err == nil && mine != other {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}
