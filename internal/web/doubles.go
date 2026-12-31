package web

import (
	"cmp"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// The page of the same recording in several files (Z-06).
const doublesPath = "/wartung/doppelte"

// doublesShown is how many groups a page lists.
const doublesShown = 50

// keyField names the group to hide or show.
const keyField = "gruppe"

// hiddenQuery shows the hidden groups instead of the others.
const hiddenQuery = "ausgeblendet"

type doublesData struct {
	library.Doubles
	Sets       []doubleSet
	OfHidden   bool // the page lists the hidden groups
	CanRemove  bool // albums that are there twice can be looked for
	ReadOnly   bool // nothing can be removed now
	Back, More string
}

func (s *server) doublesPage(w http.ResponseWriter, r *http.Request) {
	list, base := model.ListedDoubles, doublesPath+"?"
	if r.URL.Query().Has(hiddenQuery) {
		list, base = model.HiddenDoubles, doublesPath+"?"+hiddenQuery+"=1&"
	}
	// The service cuts the list; behind its end it is asked again for the last page.
	at := rowAddress(r.URL.Query(), base, "")
	found, err := s.Library.Doubles(list, at.value(), doublesShown)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	part := window(found.Total, doublesShown, at)
	if found.Total > 0 && at.value() >= found.Total {
		if found, err = s.Library.Doubles(list, part.From-1, doublesShown); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	data := doublesData{Doubles: found, OfHidden: list == model.HiddenDoubles, CanRemove: s.AlbumCare.CanBack(), ReadOnly: !s.History.Writes(), Back: part.Back, More: part.More}
	if data.Sets, err = s.doubleSets(found.Groups); err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "doppelte", "doubles.title", data)
}

// doubleSet are the groups whose files lie in the same albums: mostly one album
// that is there twice. A column stands for an album, a row for a group.
type doubleSet struct {
	Albums  []doubleAlbum
	Rows    []doubleRow
	Queue   string // for data-queue
	Sampler bool   // one of the albums is a compilation
}

type doubleAlbum struct {
	Card   model.Card
	By     string
	Column string // tells it from the others: its title, else its folder
}

type doubleRow struct {
	Key, Title, Artist string
	Copies             [][]doubleCopy // per album
}

type doubleCopy struct {
	model.DoubleTrack
	At    int    // its place in the queue
	Said  string // what its row does not say of it, or ""
	Heard string // what the player calls it
}

// doubleSets puts the groups of the same albums, which stand together, into one
// set each.
func (s *server) doubleSets(groups []model.DoubleGroup) ([]doubleSet, error) {
	var folders []string
	for _, group := range groups {
		folders = append(folders, albumsWith(group)...)
	}
	faces, err := s.Library.Faces(folders)
	if err != nil {
		return nil, err
	}

	var out []doubleSet
	for start := 0; start < len(groups); {
		in, end := albumsWith(groups[start]), start+1
		for end < len(groups) && slices.Equal(in, albumsWith(groups[end])) {
			end++
		}
		out = append(out, setOf(in, groups[start:end], faces))
		start = end
	}
	return out, nil
}

// albumsWith are the albums the files of a group lie in, each once and in order.
func albumsWith(group model.DoubleGroup) []string {
	var out []string
	for _, file := range group.Tracks {
		out = append(out, file.Folder)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func setOf(folders []string, groups []model.DoubleGroup, faces map[string]model.Face) doubleSet {
	set := doubleSet{Albums: make([]doubleAlbum, len(folders))}
	list := playing{Key: doublesPath + "#" + strings.Join(folders, "\n"), Link: doublesPath}
	for _, group := range groups {
		row := doubleRow{Key: group.Key, Title: cmp.Or(group.Tracks[0].Title, group.Tracks[0].Name), Artist: group.Tracks[0].Artist, Copies: make([][]doubleCopy, len(folders))}
		for _, file := range group.Tracks {
			at := slices.Index(folders, file.Folder)
			set.Albums[at] = doubleAlbum{By: file.AlbumArtist,
				Card: model.Card{Folder: file.Folder, Title: cmp.Or(file.Album, copyName(file)), Color: faces[file.Folder].Color}}
			track := versionOf(group.Key, file)
			if faces[file.Folder].Color != "" {
				track.Cover = coverPath(file.Folder)
			}
			row.Copies[at] = append(row.Copies[at], doubleCopy{DoubleTrack: file, At: len(list.Tracks), Heard: cmp.Or(file.Title, file.Name) + " (" + copyName(file) + ")"})
			list.Tracks = append(list.Tracks, track)
		}
		row.tell()
		set.Rows, set.Sampler = append(set.Rows, row), set.Sampler || group.Sampler
	}
	set.Queue = list.json()
	nameColumns(set.Albums)
	return set
}

// tell has each copy say what tells it from its row: another title or artist,
// and its file, if the album holds several.
func (r *doubleRow) tell() {
	for _, copies := range r.Copies {
		for i, c := range copies {
			var said []string
			title := cmp.Or(c.Title, c.Name)
			others := c.Artist != r.Artist && c.Artist != ""
			if others || title != r.Title {
				said = append(said, title)
			}
			if others {
				said = append(said, c.Artist)
			}
			if len(copies) > 1 && title != c.Name {
				said = append(said, c.Name)
			}
			copies[i].Said = strings.Join(said, " · ")
		}
	}
}

// nameColumns heads each column with the title of its album, those with the same
// title with their folder.
func nameColumns(albums []doubleAlbum) {
	seen := map[string]int{}
	for _, a := range albums {
		seen[a.Card.Title]++
	}
	for i, a := range albums {
		albums[i].Column = a.Card.Title
		if seen[a.Card.Title] > 1 {
			albums[i].Column = path.Base(a.Card.Folder)
		}
	}
}

// versionOf has a file of a group as one version of its title, so that switching
// among them keeps the place.
func versionOf(key string, file model.DoubleTrack) queued {
	row := model.TrackRow{Track: model.Track{Audio: model.Audio{Codec: file.Codec}, Length: file.Length}, Name: file.Name, Title: file.Title, Artist: file.Artist}
	track := soundOf(musicTonePath, url.Values{folderParam: {file.Folder}}, row)
	track.Group, track.Version = key, copyName(file)
	return track
}

// copyName tells the copies of a title apart: by the folder, or by the album for
// one right in the music folder.
func copyName(file model.DoubleTrack) string {
	if file.Folder == top {
		return cmp.Or(file.Album, file.Name)
	}
	return file.Folder
}

func (s *server) hideDoubles(w http.ResponseWriter, r *http.Request) {
	s.listDoubles(w, r, s.Library.HideDoubles, doublesPath)
}

func (s *server) showDoubles(w http.ResponseWriter, r *http.Request) {
	s.listDoubles(w, r, s.Library.ShowDoubles, doublesPath+"?"+hiddenQuery+"=1")
}

// listDoubles moves the group the form names to the other list, and shows the
// page it was sent from.
func (s *server) listDoubles(w http.ResponseWriter, r *http.Request, move func(key string) error, page string) {
	if !readForm(w, r, formLimit) {
		return
	}
	s.goOn(w, r, page, move(r.PostFormValue(keyField)))
}
