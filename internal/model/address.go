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

// shortestKey is the length from which HideKeys hides a part of an address
// quoted by itself; shorter ones are ordinary words.
const shortestKey = 6

// WithoutKeys keeps of what follows the "?" of an address only the numbers,
// which name an album: ".../item?id=12&token=x#top" is ".../item?id=12". The
// rest may be a key to a download, and where an album comes from is stored
// and sent to MusicBrainz.
func WithoutKeys(address string) string {
	address, _, _ = strings.Cut(address, "#")
	page, query, _ := strings.Cut(address, "?")
	var kept []string
	for _, part := range strings.Split(query, "&") {
		if namesAlbum(part) {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return page
	}
	return page + "?" + strings.Join(kept, "&")
}

// namesAlbum says whether a part of a query is a number, as "id=12".
func namesAlbum(part string) bool {
	_, value, _ := strings.Cut(part, "=")
	return albumNumber.MatchString(value)
}

// HideKeys is a text that may quote address, without what WithoutKeys takes
// from it: the address is cut, a part quoted by itself becomes "***".
func HideKeys(text, address string) string {
	cut := WithoutKeys(address)
	if cut == address {
		return text
	}
	text = strings.ReplaceAll(text, address, cut)

	rest, fragment, _ := strings.Cut(address, "#")
	_, query, _ := strings.Cut(rest, "?")
	for _, part := range append(strings.Split(query, "&"), fragment) {
		if namesAlbum(part) {
			continue
		}
		name, value, named := strings.Cut(part, "=")
		if !named {
			value = name
		}
		if len(value) < shortestKey {
			continue
		}
		text = strings.ReplaceAll(text, value, "***")
		if plain, err := url.QueryUnescape(value); err == nil {
			text = strings.ReplaceAll(text, plain, "***")
		}
	}
	return text
}
