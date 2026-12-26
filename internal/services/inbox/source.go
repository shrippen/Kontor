package inbox

import (
	"errors"
	"net/url"
	"path"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// ErrSource means a text is no address of a web page.
var ErrSource = model.BadInput("not the address of a web page (https://…)")

// longestSource is the most letters an address may have.
const longestSource = 500

// Come is where an album of the inbox comes from.
type Come struct{ URL, Host string }

// SetSource keeps the page an album comes from and queues a search, which
// looks for it in MusicBrainz too (W-02). An empty address forgets it, and
// nothing is searched. The files stay as they are.
func (s *Service) SetSource(folder, address string) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	if _, err := s.known(folder); err != nil {
		return err
	}
	if prepare.IsBootleg(folder) {
		return ErrNoRelease
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return s.matches.SetSource(path.Base(folder), "")
	}
	if model.WebPage(address, longestSource) == nil {
		return ErrSource
	}

	sources, err := s.matches.Sources()
	if err != nil {
		return err
	}
	name := path.Base(folder)
	if err := s.matches.SetSource(name, model.WithoutKeys(address)); err != nil {
		return err
	}
	// The owner sees only the failure, so nothing is to be kept then.
	if err := s.askSearch(folder); err != nil {
		return errors.Join(err, s.matches.SetSource(name, sources[name]))
	}
	return nil
}

// pageOf is the page a folder comes from, for its search.
func (s *Service) pageOf(folder string) (string, error) {
	sources, err := s.matches.Sources()
	return sources[path.Base(folder)], err
}

// comeFrom is the source of a folder among all, for the page.
func comeFrom(sources map[string]string, folder string) Come {
	address := sources[path.Base(folder)]
	link, err := url.Parse(address)
	if err != nil {
		return Come{}
	}
	return Come{URL: address, Host: link.Host}
}
