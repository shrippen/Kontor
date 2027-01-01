package settings

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const (
	// publicMusicBrainz is the public service, and publicHost its domain.
	publicMusicBrainz = "https://musicbrainz.org/ws/2/"
	publicHost        = "musicbrainz.org"

	// publicPace is all the public service allows; maxPace is for a mirror.
	publicPace = 1
	maxPace    = 50
)

// The errors name no address: it may hold a password.
var (
	errMusicBrainzURL = fault(faultMirrorURL, errors.New("musicbrainz: url: need an address such as "+publicMusicBrainz+", without user, password or query"), "musicbrainz.url")
	errWholePace      = fault(faultPace, errors.New("musicbrainz: per_second: need a whole number"), "musicbrainz.per_second")
	errPublicPace     = fault(faultPublicPace, errors.New("musicbrainz: per_second: musicbrainz.org allows 1; more only for a mirror of your own"), "musicbrainz.per_second")
)

// MusicBrainz is the web service asked for releases.
type MusicBrainz struct {
	URL string `yaml:"url"`
	// PerSecond is how many requests may go out each second.
	PerSecond wholeNumber `yaml:"per_second"`
}

// wholeNumber refuses e.g. 1.5, which yaml would cut to 1.
type wholeNumber int

func (n *wholeNumber) UnmarshalYAML(node *yaml.Node) error {
	if node.ShortTag() != "!!int" {
		return errWholePace
	}
	return node.Decode((*int)(n))
}

func defaultMusicBrainz() MusicBrainz {
	return MusicBrainz{URL: publicMusicBrainz, PerSecond: publicPace}
}

func (m MusicBrainz) check() error {
	address, ok := webAddressOf(m.URL)
	if !ok || address.Hostname() == "" {
		return errMusicBrainzURL
	}
	// Requests turn e.g. full-width letters into ASCII ones, past the check of
	// the public host below.
	host := address.Hostname()
	if strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return errMusicBrainzURL
	}
	if m.PerSecond < publicPace || m.PerSecond > maxPace {
		return fault(faultPace, fmt.Errorf("musicbrainz: per_second: from %d to %d, got %d", publicPace, maxPace, m.PerSecond), "musicbrainz.per_second")
	}

	// e.g. Beta.MusicBrainz.org.:443
	host = strings.TrimRight(strings.ToLower(host), ".")
	public := host == publicHost || strings.HasSuffix(host, "."+publicHost)
	if public && m.PerSecond > publicPace {
		return errPublicPace
	}
	return nil
}

// slashed ends the address with "/", as paths follow it.
func (m MusicBrainz) slashed() MusicBrainz {
	m.URL = strings.TrimSuffix(m.URL, "/") + "/"
	return m
}
