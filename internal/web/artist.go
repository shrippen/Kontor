package web

import (
	"net/http"
	"net/url"

	"kontor/internal/model"
	"kontor/internal/services/library"
	"kontor/internal/services/watch"
)

// The page of an artist (#462): the albums that are there, concerts, and what
// is missing, if MusicBrainz knows the artist.
//
//	/kuenstler/<MusicBrainz ID>
//	/kuenstler?name=Ann         by the name alone; leads to the ID if it has one
const artistField = "name"

// missingAnchor is the place of what is missing on the page.
const missingAnchor = "#fehlt"

type artistData struct {
	watch.Discography // its Name is that of the page; without an ID nothing else is set

	Own        library.ByArtist
	Shown      []model.Card // of the own albums, on this page
	Count      int          // of the own albums
	Pages      cut
	Concerts   []concertRow
	Portrait   bool // the library has albums to put a picture on
	Searchable bool // no ID is known, so MusicBrainz can be searched for the name

	// Missing is what a work asks of its page: always false, as the whole list
	// is of missing ones.
	Missing bool
}

// artistURL leads to the page of an artist: by the ID, or by the name.
func artistURL(id, name string) string {
	if id != model.VariousArtistsID && watch.ValidID(id) {
		return artistsPath + "/" + url.PathEscape(id)
	}
	return artistsPath + "?" + url.Values{artistField: {name}}.Encode()
}

// showArtist is the page of an artist MusicBrainz has an ID for.
func (s *server) showArtist(w http.ResponseWriter, r *http.Request, found watch.Discography) {
	var folders []string
	for _, section := range found.Sections {
		for _, work := range section.Works {
			if work.Folder != "" {
				folders = append(folders, work.Folder)
			}
		}
	}
	own, err := s.Library.ByID(found.ID, found.Name, folders)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if found.ID == model.VariousArtistsID {
		s.renderArtist(w, r, artistData{Discography: watch.Discography{Name: own.Name}, Own: own})
		return
	}
	concerts, err := s.concertsOf(found.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	portrait, err := s.Library.Portrayable(found.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	sections, more := own.Fill(found.Sections)
	found.Sections, found.Have = missing(sections), found.Have+more
	s.renderArtist(w, r, artistData{Discography: found, Own: own, Concerts: concerts, Portrait: portrait})
}

// artistByName is the page of a name. Without one the address is an old one of
// the watched.
func (s *server) artistByName(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get(artistField)
	if name == "" {
		oldArtists(w, r)
		return
	}
	own, err := s.Library.ByName(name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(own.IDs) == 1 {
		http.Redirect(w, r, artistURL(own.IDs[0], own.Name), http.StatusFound)
		return
	}
	nobody := own.Various || model.SameAnyCase(own.Name, model.VariousArtists)
	s.renderArtist(w, r, artistData{Discography: watch.Discography{Name: own.Name}, Own: own, Searchable: len(own.IDs) == 0 && !nobody})
}

func (s *server) renderArtist(w http.ResponseWriter, r *http.Request, data artistData) {
	data.Count = len(data.Own.Albums)
	if data.Count > 0 {
		data.Shown, data.Pages = cutList(data.Own.Albums, pageSize, pageAddress(r.URL.Query(), pageField, ""))
	}
	s.render(w, r, "kuenstler", "watch.title", data)
}

// concertsOf are the announced concerts of an artist near the owner.
func (s *server) concertsOf(id string) ([]concertRow, error) {
	found, err := s.Concerts.Overview()
	if err != nil {
		return nil, err
	}
	var out []concertRow
	for _, c := range found.Concerts {
		if c.Artist == id {
			out = append(out, concertRowOf(c))
		}
	}
	return out, nil
}
