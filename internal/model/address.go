package model

import (
	"regexp"
	"strings"
)

// albumNumber is an album's number at a shop.
var albumNumber = regexp.MustCompile(`^[0-9]{1,15}$`)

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
