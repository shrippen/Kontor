package library

import (
	"errors"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/paths"
)

// exampleTries is how many albums are looked at for one that would move: the
// page of the rules asks each time it opens.
const exampleTries = 20

// Example is one album of the catalogue under some path rules.
type Example struct {
	Folder, Artist, Title string // Folder is "" without an example
	Color                 string // of its cover; "" without one
	New                   string // the folder the rules want; Folder when it stays
	File                  string // the name of its first file then
}

// Example shows on one album what the rules in text do, without a look at all
// others, as Try takes.
func (s *Service) Example(text string) (Example, error) {
	rules, err := rulesOf(text)
	if err != nil {
		return Example{}, err
	}
	names, err := s.names()
	if err != nil {
		return Example{}, err
	}
	return s.example(rules, names, nil)
}

// example takes the first of moves that can move, else looks for one.
func (s *Service) example(rules *paths.Rules, names albumNames, moves []Move) (Example, error) {
	out, err := s.findExample(rules, names, moves)
	if err != nil || out.Folder == "" {
		return Example{}, err
	}
	colors, err := s.albums.Colors([]string{out.Folder})
	out.Color = colors[out.Folder]
	return out, err
}

func (s *Service) findExample(rules *paths.Rules, names albumNames, moves []Move) (Example, error) {
	for _, m := range moves {
		if m.New != "" && m.New != m.Folder && !m.Clash {
			return names.example(m.Folder, spot{dir: m.New, file: m.File}), nil
		}
	}

	wanted, err := s.albums.Wanted()
	if err != nil {
		return Example{}, err
	}
	var stays Example
	for _, folder := range names.candidates(wanted) {
		to, err := s.placeOne(rules, folder)
		if err != nil {
			return Example{}, err
		}
		_, taken := names.albums[to.dir]
		if to.dir != "" && to.dir != folder && !taken {
			return names.example(folder, to), nil
		}
		if to.dir == folder && stays.Folder == "" {
			stays = names.example(folder, to)
		}
	}
	return stays, nil
}

// placeOne works out where rules want one album, as if it were alone.
func (s *Service) placeOne(rules *paths.Rules, folder string) (spot, error) {
	var out spot
	err := s.albums.FirstTrack(folder, func(folder, name string, tags model.Tags) error {
		var err error
		out, err = place(rules, first{folder: folder, name: name, tags: tags}, nil)
		return err
	})
	if errors.Is(err, paths.ErrRule) {
		return spot{}, errors.Join(ErrRules, err)
	}
	return out, err
}

// albumName is what an album is called.
type albumName struct{ artist, title string }

// albumNames holds the names of all albums.
type albumNames struct {
	folders []string // in order
	albums  map[string]albumName
	titled  map[string]int // albums of a title, in lower case
}

func (s *Service) names() (albumNames, error) {
	out := albumNames{albums: map[string]albumName{}, titled: map[string]int{}}
	err := s.albums.Names(func(folder, artist, title string) {
		out.folders = append(out.folders, folder)
		out.albums[folder] = albumName{artist: artist, title: title}
		out.titled[strings.ToLower(title)]++
	})
	return out, err
}

func (n albumNames) example(folder string, to spot) Example {
	album := n.albums[folder]
	return Example{Folder: folder, Artist: album.artist, Title: album.title, New: to.dir, File: to.file}
}

// candidates are the first albums to look at, those the last scan wanted
// elsewhere before the others. One that shares its title is none: %aunique
// tells it apart only with all albums at hand.
func (n albumNames) candidates(wanted map[string]model.Wanted) []string {
	alone := slices.DeleteFunc(slices.Clone(n.folders), func(folder string) bool {
		return wanted[folder].NoPath || n.titled[strings.ToLower(n.albums[folder].title)] > 1
	})
	slices.SortStableFunc(alone, func(a, b string) int { return misplaced(wanted[b]) - misplaced(wanted[a]) })
	return alone[:min(len(alone), exampleTries)]
}

func misplaced(w model.Wanted) int {
	if w.Path == "" {
		return 0
	}
	return 1
}
