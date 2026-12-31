package web

import (
	"net/http"
	"regexp"
)

const (
	aboutPath = "/ueber"
	siteURL   = "https://shrippen.github.io/Kontor/"
	sourceURL = "https://github.com/shrippen/Kontor"
)

// released is a version with an entry in the changelog; that of a build
// between two releases has none.
var released = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

type aboutData struct {
	Version       string
	News          string // address of what is new in it
	Source, Site  string
	License, Bugs string
	Parts         []aboutPart
}

// aboutPart is a program or library Kontor could not do without.
type aboutPart struct{ Name, Link, Does string }

var aboutParts = []aboutPart{
	{"wrtag", "https://github.com/sentriz/wrtag", "about.wrtag"},
	{"TagLib", "https://taglib.org", "about.taglib"},
	{"FFmpeg", "https://ffmpeg.org", "about.ffmpeg"},
	{"Chromaprint", "https://acoustid.org/chromaprint", "about.chromaprint"},
	{"keyfinder-cli", "https://github.com/evanpurkhiser/keyfinder-cli", "about.keyfinder"},
	{"MusicBrainz", "https://musicbrainz.org", "about.musicbrainz"},
}

func (s *server) aboutPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "ueber", "about.title", aboutData{Version: s.Version, News: newsOf(s.Version), Source: sourceURL, Site: siteURL,
		License: sourceURL + "/blob/main/LICENSE", Bugs: sourceURL + "/issues", Parts: aboutParts})
}

// newsOf is where the changes of a version stand.
func newsOf(version string) string {
	if released.MatchString(version) {
		return siteURL + "#v" + version
	}
	return siteURL + "#changes"
}
