package web

import (
	"cmp"
	"net/http"
	"net/url"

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
	Heard      []string // per group its queue, for data-queue
	OfHidden   bool     // the page lists the hidden groups
	CanRemove  bool     // albums that are there twice can be looked for
	ReadOnly   bool     // nothing can be removed now
	Back, More string
}

func (s *server) doublesPage(w http.ResponseWriter, r *http.Request) {
	list, base := model.ListedDoubles, doublesPath+"?"
	if r.URL.Query().Has(hiddenQuery) {
		list, base = model.HiddenDoubles, doublesPath+"?"+hiddenQuery+"=1&"
	}
	// The service cuts the list; behind its end it is asked again for the last page.
	at := rowAddress(r.URL.Query(), base, "")
	found, err := s.library.Doubles(list, at.value(), doublesShown)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	part := window(found.Total, doublesShown, at)
	if found.Total > 0 && at.value() >= found.Total {
		if found, err = s.library.Doubles(list, part.From-1, doublesShown); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	data := doublesData{Doubles: found, OfHidden: list == model.HiddenDoubles, CanRemove: s.albumCare.CanBack(), ReadOnly: !s.history.Writes(), Back: part.Back, More: part.More}
	for _, group := range found.Groups {
		data.Heard = append(data.Heard, versionsOf(group))
	}
	s.render(w, r, "doppelte", "doubles.title", data)
}

// versionsOf has the files of a group as versions of one title, so that
// switching among them keeps the place.
func versionsOf(group model.DoubleGroup) string {
	list := playing{Key: doublesPath + "#" + group.Key, Link: doublesPath}
	for _, file := range group.Tracks {
		row := model.TrackRow{Track: model.Track{Audio: model.Audio{Codec: file.Codec}, Length: file.Length}, Name: file.Name, Title: file.Title}
		track := soundOf(musicTonePath, url.Values{folderParam: {file.Folder}}, row)
		track.Group, track.Version = group.Key, copyName(file)
		list.Tracks = append(list.Tracks, track)
	}
	return list.json()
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
	s.listDoubles(w, r, s.library.HideDoubles, doublesPath)
}

func (s *server) showDoubles(w http.ResponseWriter, r *http.Request) {
	s.listDoubles(w, r, s.library.ShowDoubles, doublesPath+"?"+hiddenQuery+"=1")
}

// listDoubles moves the group the form names to the other list, and shows the
// page it was sent from.
func (s *server) listDoubles(w http.ResponseWriter, r *http.Request, move func(key string) error, page string) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := move(r.PostFormValue(keyField)); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, page, http.StatusSeeOther)
}
