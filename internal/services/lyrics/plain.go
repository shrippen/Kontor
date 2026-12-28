package lyrics

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// PlainsShown is how many albums the page lists, and writes, at once.
const PlainsShown = 50

// PlainFile is a .txt that becomes a .lrc.
type PlainFile struct {
	Name, Text string
	Clear      bool // else its letters are not known, and it stays
}

// KeptFile is a .txt that stays, as the files beside it have no words.
type KeptFile struct{ Name, Beside string }

// PlainAlbum is the plain lyrics of one album (Y-06).
type PlainAlbum struct {
	Album   model.Album
	Convert []PlainFile
	Spare   []string // hidden by other lyrics: to the trash
	Kept    []KeptFile
	Stamp   string // of what is listed, sent back with the yes
}

// Plains is what the page of the plain lyrics shows.
type Plains struct {
	Albums []PlainAlbum
	Total  int // albums with plain lyrics
	Page   int // which PlainsShown of them these are, from 0
	Can    bool
}

// Plains lists a page of the albums with plain lyrics, of all or of those in
// only, from the database alone. A page past the end is the last one.
func (s *Service) Plains(page int, only ...string) (Plains, error) {
	found, err := s.parts.Albums.Plains()
	if err != nil {
		return Plains{}, err
	}
	folders := slices.Sorted(maps.Keys(found))
	if len(only) > 0 {
		wanted := make(map[string]bool, len(only))
		for _, folder := range only {
			wanted[folder] = true
		}
		folders = slices.DeleteFunc(folders, func(f string) bool { return !wanted[f] })
	}

	out := Plains{Total: len(folders), Can: s.parts.Mode == Writable}
	out.Page = max(min(page, (len(folders)-1)/PlainsShown), 0)
	first := out.Page * PlainsShown
	for _, folder := range folders[first:min(len(folders), first+PlainsShown)] {
		entry, err := s.parts.Albums.Entry(folder)
		if model.KindOf(err) == model.KindNotFound {
			continue // the album went since the scan
		}
		if err != nil {
			return out, err
		}
		if album := plainOf(entry); album.Stamp != "" {
			out.Albums = append(out.Albums, album)
		}
	}
	return out, nil
}

// plainOf tells the plain lyrics of an album; its Stamp is "" without any.
func plainOf(entry model.Entry) PlainAlbum {
	files := slices.Clone(entry.Others)
	for _, track := range entry.Tracks {
		files = append(files, model.File{Name: track.Name})
	}
	convert, hidden := checks.PlainFiles(files)
	spare, kept := hiding(hidden, entry.Lyrics, entry.Tracks)

	out := PlainAlbum{Album: entry.Album, Spare: spare, Kept: kept}
	said := []string{strings.Join(spare, "/")}
	for _, name := range spare {
		// Its words go to the trash with it: they are part of what was shown.
		if i := slices.IndexFunc(entry.Lyrics, func(f model.LyricFile) bool { return f.Name == name }); i >= 0 {
			said = append(said, entry.Lyrics[i].Text)
		}
	}
	for _, name := range convert {
		i := slices.IndexFunc(entry.Lyrics, func(f model.LyricFile) bool { return f.Name == name })
		if i < 0 || entry.Lyrics[i].Text == "" {
			continue // nothing in it to carry over: it stays
		}
		file := entry.Lyrics[i]
		out.Convert = append(out.Convert, PlainFile{Name: name, Text: file.Text, Clear: file.Clear})
		said = append(said, name, file.Text)
	}
	for _, one := range out.Kept {
		said = append(said, one.Name)
	}
	if len(out.Convert)+len(out.Spare)+len(out.Kept) > 0 {
		out.Stamp = model.ContentSum(strings.Join(said, "\n"))
	}
	return out
}

// Convert turns the .txt of an album into .lrc without times, and moves those
// hidden by the words of other lyrics to the trash, as one change of the run (see
// albumcare.Task). stamp is that of what the page showed. A .txt whose letters
// are not known stays: ErrUnclear.
func (s *Service) Convert(folder, stamp string, run int64) error {
	if err := s.writable(); err != nil {
		return err
	}
	entry, err := s.now(folder)
	if err != nil {
		return err
	}
	found := plainOf(entry)
	if found.Stamp != stamp {
		return ErrStale
	}

	var write []plan.TextFile
	var away []plan.Gone
	taken := map[string]bool{}
	unclear := 0
	gone := func(name string) error {
		sum, err := s.sum(path.Join(folder, name))
		away = append(away, plan.Gone{Path: path.Join(folder, name), Sum: sum})
		return err
	}

	for _, txt := range found.Convert {
		file := beside(folder, txt.Name, model.ExtLRC)
		text, _, err := scan.Whole(s.parts.Folders, model.Place{Root: model.RootLibrary, Rel: path.Join(folder, txt.Name)})
		if errors.Is(err, scan.ErrUnclear) || errors.Is(err, scan.ErrLong) || taken[file] {
			unclear++
			continue
		}
		if err != nil {
			return err
		}
		taken[file] = true
		write = append(write, plan.TextFile{Path: file, Content: text})
		if err := gone(txt.Name); err != nil {
			return err
		}
	}
	for _, name := range found.Spare {
		if err := gone(name); err != nil {
			return err
		}
	}

	if len(write)+len(away) > 0 {
		if err := s.write(entry, write, away, run, nil); err != nil {
			return err
		}
	}
	if unclear > 0 {
		return ErrUnclear
	}
	return nil
}
