package model

import (
	"net/url"
	"regexp"
	"strings"
)

// albumNumber is an album's number at a shop.
var albumNumber = regexp.MustCompile(`^[0-9]{1,15}$`)

// WebPage reads the address of a web page of at most so many letters; nil when
// the text is none. One with a password is refused: addresses are stored, and
// that of an album is sent to MusicBrainz.
func WebPage(text string, longest int) *url.URL {
	page, err := url.Parse(text)
	if err != nil || len(text) > longest || page.Host == "" || page.User != nil {
		return nil
	}
	if page.Scheme != "http" && page.Scheme != "https" {
		return nil
	}
	return page
}

// WithoutKeys keeps of what follows the "?" of an address only the numbers,
// which name an album: ".../item?id=12&token=x#top" is ".../item?id=12". The
// rest may be a key to a download, and where an album comes from is stored
// and sent to MusicBrainz.
func WithoutKeys(address string) string {
	address, _, _ = strings.Cut(address, "#")
	page, query, _ := strings.Cut(address, "?")
	var kept []string
	for _, part := range strings.Split(query, "&") {
		if _, value, _ := strings.Cut(part, "="); albumNumber.MatchString(value) {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return page
	}
	return page + "?" + strings.Join(kept, "&")
}
