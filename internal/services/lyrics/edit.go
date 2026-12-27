package lyrics

import (
	"errors"
	"path"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/lrc"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
	"kontor/internal/wrkit"
)

var (
	// ErrFixed means Kontor cannot write this kind of file, or not all its
	// letters.
	ErrFixed = model.BadInput("Kontor cannot change this file")
	// ErrBadTime means a line has a time that cannot be read.
	ErrBadTime = model.BadInput("a time cannot be read")
	// ErrEmpty means there would be no text left.
	ErrEmpty = model.BadInput("the text is empty")
)

// Draft is the lyrics of a track as they are, to be changed.
type Draft struct {
	Album model.Album
	Track model.TrackRow
	File  string // the file that would be written, beside the track
	From  string // the file the text is from, "" if it is from the tag or new
	Text  string
	Stamp string // tells whether it is still the same
	Fixed bool   // the file cannot be written by Kontor
	Can   bool   // files may be written
}

// draftOf says what of a track is to be changed: the file Navidrome shows. A
// .txt becomes a .lrc, the tag's words a new file (Y-03); an .elrc stays one
// and no .lrc with less stands before it (Y-05).
func draftOf(entry model.Entry, track model.TrackRow) Draft {
	out := Draft{Album: entry.Album, Track: track}
	side, ok := checks.Sidecar(track.Name, entry.Lyrics)
	ext := strings.ToLower(path.Ext(side.Name))
	switch {
	case !ok:
		out.Text = scan.Shown(wrkit.Get(track.Tags, model.TagLyrics))
		ext = match.LyricExt(out.Text)
	case ext == model.ExtLRC || ext == model.ExtELRC:
		out.File, out.From, out.Text, out.Fixed = side.Name, side.Name, side.Text, !side.Clear
	case ext == model.ExtTXT:
		out.From, out.Text, out.Fixed = side.Name, side.Text, !side.Clear
		ext = match.LyricExt(side.Text)
	default:
		out.File, out.From, out.Text, out.Fixed = side.Name, side.Name, side.Text, true
	}
	if out.File == "" {
		out.File = strings.TrimSuffix(track.Name, path.Ext(track.Name)) + ext
	}
	out.Stamp = model.ContentSum(out.File + "\n" + out.Text)
	return out
}

// Draft is the editor of one track, from the database alone.
func (s *Service) Draft(folder, name string) (Draft, error) {
	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return Draft{}, err
	}
	track, ok := trackOf(entry, name)
	if !ok {
		return Draft{}, ErrNoTrack
	}
	out := draftOf(entry, track)
	out.Can = s.parts.Mode == Writable
	return out, nil
}

// Input is what the editor sends: the text, and times to shift. From and To
// limit the shift to the lines in between; "" is the start or the end.
type Input struct {
	Stamp, Text, Shift, From, To string
}

// Checked is the text as it would be written.
type Checked struct {
	Draft
	Result   string
	Problems []lrc.Problem
	Wrong    bool // what to shift by, or the range, cannot be read
	Bad      bool // a time cannot be read: it cannot be written
	Same     bool // nothing would change
	Empty    bool // there is no text: it cannot be written
	Floored  int  // lines the shift piles up at 00:00, if more than one
}

// Check applies the shift and looks at the times. Nothing is written.
func (s *Service) Check(folder, name string, in Input) (Checked, error) {
	draft, err := s.Draft(folder, name)
	if err != nil {
		return Checked{}, err
	}
	if draft.Stamp != in.Stamp {
		return Checked{}, ErrStale
	}
	if draft.Fixed {
		return Checked{}, ErrFixed
	}

	text := lrc.Parse(scan.Shown(in.Text))
	out := Checked{Draft: draft}
	if in.Shift != "" {
		by, span, ok := shiftOf(in)
		out.Wrong = !ok
		if ok {
			if count := text.Floored(by, span); count > 1 {
				out.Floored = count
			}
			text = text.Shift(by, span)
		}
	}
	out.Result, out.Problems = text.String(), text.Check()
	for _, problem := range out.Problems {
		out.Bad = out.Bad || problem.Flaw == lrc.Unreadable
	}
	out.Same = out.Result == draft.Text && draft.From == draft.File
	out.Empty = strings.TrimSpace(out.Result) == ""
	return out, nil
}

func shiftOf(in Input) (by time.Duration, span lrc.Span, ok bool) {
	by, ok = lrc.ParseTime(in.Shift)
	for _, bound := range []struct {
		typed string
		into  *time.Duration
	}{{in.From, &span.From}, {in.To, &span.To}} {
		if strings.TrimSpace(bound.typed) == "" {
			continue
		}
		at, read := lrc.ParseTime(bound.typed)
		*bound.into, ok = at, ok && read && at >= 0
	}
	return by, span, ok
}

// AskSave queues writing the text the preview showed.
func (s *Service) AskSave(folder, name, stamp, text string) error {
	if err := s.writable(); err != nil {
		return err
	}
	checked, err := s.Check(folder, name, Input{Stamp: stamp, Text: text})
	switch {
	case err != nil:
		return err
	case checked.Bad:
		return ErrBadTime
	case checked.Empty:
		return ErrEmpty
	}
	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return err
	}
	track, ok := trackOf(entry, name)
	if !ok {
		return ErrNoTrack
	}
	saved := &savedText{Name: []byte(name), Song: queryOf(entry.Album, track), Stamp: stamp, Text: checked.Result}
	return jobs.AddData(s.parts.Queue, runWrite, folder, written{Saved: saved}, s.writeWork)
}

// save writes the text, if the files are still what the editor was made from.
// The file keeps its line endings.
func (s *Service) save(folder, name, stamp, text string) error {
	entry, err := s.now(folder)
	if err != nil {
		return err
	}
	track, ok := trackOf(entry, name)
	if !ok {
		return ErrStale
	}
	draft := draftOf(entry, track)
	if draft.Stamp != stamp || draft.Fixed {
		return ErrStale
	}

	file := plan.TextFile{Path: path.Join(folder, draft.File), Content: text + "\n"}
	if draft.From == draft.File {
		old, _, err := scan.Whole(s.parts.Folders, model.Place{Root: model.RootLibrary, Rel: file.Path})
		if err != nil {
			return err
		}
		file.Content = lrc.Parse(old).Like(text)
		if file.Sum, err = s.sum(file.Path); err != nil {
			return err
		}
	}
	err = s.write(entry, []plan.TextFile{file}, nil, 0, nil)
	if errors.Is(err, plan.ErrSame) {
		return nil // a second press
	}
	return err
}
