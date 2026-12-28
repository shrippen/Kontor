package library

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"kontor/internal/drivers/beets"
	"kontor/internal/model"
)

// ErrNoScan means the catalogue is empty: beets' folders could not be
// matched to the disk's spelling.
var ErrNoScan = errors.New("the catalogue is empty; run kontor scan first")

// Difference is an album beets and the catalogue do not agree on.
type Difference struct {
	Folder string
	What   string // "only in beets", "tracks" …
	Beets  string
	Kontor string
}

// FromBeets takes over what only the library.db of beets knows, and reports
// where it differs from the files. Run it after a scan.
func (s *Service) FromBeets(file string) ([]Difference, error) {
	known, err := beets.Read(file)
	if err != nil {
		return nil, err
	}
	all, err := s.albums.All()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNoScan
	}

	known = inLibrary(known, all)
	// Of two albums in one folder the first keeps its notes; compare
	// reports the second.
	notes := make([]model.Note, 0, len(known))
	noted := map[string]bool{}
	for _, album := range known {
		if !album.Outside && !noted[album.Note.Folder] {
			notes = append(notes, album.Note)
			noted[album.Note.Folder] = true
		}
	}
	if err := s.albums.Note(notes); err != nil {
		return nil, err
	}
	return compare(known, all), nil
}

// inLibrary gives each album of beets the folder it has on disk. beets may
// know it in another case ("AIR" for "Air"), which a disk on the network
// does not tell apart, or with "ö" as one code point where the disk has two.
// Rows of one album that end up in one folder are one.
func inLibrary(known []beets.Album, all []model.Album) []beets.Album {
	disk := foldersOf(all)

	// The nearer to the disk, the earlier: of two albums in one folder the first
	// keeps its notes.
	type placed struct {
		beets.Album
		step match
	}
	sorted := make([]placed, len(known))
	for i, album := range known {
		sorted[i].Album, sorted[i].step = disk.place(album)
	}
	slices.SortStableFunc(sorted, func(a, b placed) int { return cmp.Compare(a.step, b.step) })

	type spot struct {
		id     int64
		folder string
	}
	var out []beets.Album
	at := map[spot]int{}
	for _, album := range sorted {
		key := spot{album.ID, album.Note.Folder}
		if i, found := at[key]; found {
			out[i] = joined(out[i], album.Album)
			continue
		}
		at[key] = len(out)
		out = append(out, album.Album)
	}
	return out
}

// match is how far a folder of beets is from the one on disk, the nearest first.
type match int

const (
	asWritten match = iota // also a folder the disk does not have
	otherForm
	otherCase
	otherBoth
)

// onDisk are the folders of the albums, to find those of beets among them.
// byForm and byBoth have "" where several folders are meant.
type onDisk struct {
	exact  map[string]bool
	byForm map[string]string // by model.FolderForm
	byCase map[string]string // of several, the last by name
	byBoth map[string]string // by model.AnyCaseForm
}

func foldersOf(all []model.Album) onDisk {
	out := onDisk{exact: map[string]bool{}, byForm: map[string]string{}, byCase: map[string]string{}, byBoth: map[string]string{}}
	for _, album := range all {
		out.exact[album.Folder] = true
		onlyOne(out.byForm, model.FolderForm(album.Folder), album.Folder)
		onlyOne(out.byBoth, model.AnyCaseForm(album.Folder), album.Folder)

		// ToLower would make all odd bytes of a name the same.
		if utf8.ValidString(album.Folder) {
			lower := strings.ToLower(album.Folder)
			out.byCase[lower] = max(out.byCase[lower], album.Folder)
		}
	}
	return out
}

// onlyOne keeps the folder of a key, or "" once there is a second.
func onlyOne(folders map[string]string, key, folder string) {
	if _, several := folders[key]; several {
		folder = ""
	}
	folders[key] = folder
}

// find looks for a folder of beets on disk, the nearest match first. One the
// disk does not have stays as written.
func (d onDisk) find(folder string) (string, match) {
	if d.exact[folder] {
		return folder, asWritten
	}
	if found := d.byForm[model.FolderForm(folder)]; found != "" {
		return found, otherForm
	}
	if found := d.byCase[strings.ToLower(folder)]; found != "" && utf8.ValidString(folder) {
		return found, otherCase
	}
	if found := d.byBoth[model.AnyCaseForm(folder)]; found != "" {
		return found, otherBoth
	}
	return folder, asWritten
}

// place moves an album of beets to its folder on disk. One outside the library
// has an absolute path, which no folder there matches.
func (d onDisk) place(album beets.Album) (beets.Album, match) {
	folder, step := d.find(album.Note.Folder)

	// Only another case is told: the Unicode forms look the same.
	if !model.SameFolder(album.Note.Folder, folder) {
		album.BeetsFolder = album.Note.Folder
	}
	album.Note.Folder = folder
	return album, step
}

// joined is one album of beets whose rows name its folder in two ways.
func joined(first, more beets.Album) beets.Album {
	first.Tracks += more.Tracks
	first.Note.Instrumental = append(first.Note.Instrumental, more.Note.Instrumental...)
	first.Note.Source = cmp.Or(first.Note.Source, more.Note.Source)
	first.BeetsFolder = cmp.Or(first.BeetsFolder, more.BeetsFolder)
	return first
}

func compare(known []beets.Album, all []model.Album) []Difference {
	have := make(map[string]model.Album, len(all))
	for _, album := range all {
		have[album.Folder] = album
	}

	var out []Difference
	seen := map[string]bool{}
	for _, theirs := range known {
		folder := theirs.Note.Folder
		if theirs.Outside {
			out = append(out, Difference{Folder: folder, What: "outside the library"})
			continue
		}
		if seen[folder] {
			out = append(out, Difference{Folder: folder, What: "several albums in beets"})
			continue
		}
		seen[folder] = true
		ours, ok := have[folder]
		if !ok {
			out = append(out, Difference{Folder: folder, What: "only in beets"})
			continue
		}
		delete(have, folder)
		if theirs.BeetsFolder != "" {
			out = append(out, Difference{Folder: folder, What: "folder", Beets: theirs.BeetsFolder, Kontor: folder})
		}
		out = append(out, fieldDiffs(theirs, ours)...)
	}
	for _, folder := range slices.Sorted(maps.Keys(have)) {
		out = append(out, Difference{Folder: folder, What: "only on disk"})
	}
	return out
}

func fieldDiffs(theirs beets.Album, ours model.Album) []Difference {
	var out []Difference
	for _, field := range []struct{ what, theirs, ours string }{
		{"tracks", strconv.Itoa(theirs.Tracks), strconv.Itoa(ours.Tracks)},
		{"artist", theirs.Artist, ours.Artist},
		{"title", theirs.Title, ours.Title},
		{"year", strconv.Itoa(theirs.Year), strconv.Itoa(ours.Year)},
		{"release", strings.ToLower(theirs.ReleaseID), strings.ToLower(ours.ReleaseID)},
	} {
		if field.theirs != field.ours {
			out = append(out, Difference{Folder: ours.Folder, What: field.what, Beets: field.theirs, Kontor: field.ours})
		}
	}
	return out
}
