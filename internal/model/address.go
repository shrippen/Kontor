package model

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// albumNumber is an album's number at a shop.
var albumNumber = regexp.MustCompile(`^[0-9]{1,15}$`)

var (
	escaped = regexp.MustCompile(`%[0-9A-F]{2}`)
	// slash is often left as it is where other signs are encoded.
	slash = strings.NewReplacer("%2F", "/", "%2f", "/")
)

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

// shortestKey is the length from which Keys lists a value by itself;
// shorter ones are ordinary words.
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

// Keys lists what no error may show of an address: all that WithoutKeys
// takes from it, in the ways it may be written. A short value, and one that
// also stands in what stays, is listed with its name only ("t=k3y9z"), so
// that no ordinary word is hidden.
func Keys(address string) []string {
	cut := WithoutKeys(address)
	rest, fragment, _ := strings.Cut(address, "#")
	_, query, _ := strings.Cut(rest, "?")
	// Every part of a fragment goes, numbers too.
	taken := strings.Split(fragment, "&")
	for _, part := range strings.Split(query, "&") {
		if !namesAlbum(part) {
			taken = append(taken, part)
		}
	}

	var out []string
	for _, part := range taken {
		name, value, named := strings.Cut(part, "=")
		if !named {
			name, value = "", part
		}
		if value == "" {
			continue
		}
		alone := len(value) >= shortestKey && !strings.Contains(cut, value)
		for _, spelling := range spellings(value) {
			if alone {
				out = append(out, spelling)
			} else if named {
				out = append(out, name+"="+spelling)
			}
		}
	}
	return out
}

// spellings are a value of an address as written, decoded and encoded anew:
// "a%2fb" is also "a/b" and "a%2Fb", a space "+" or "%20".
func spellings(value string) []string {
	out := []string{value}
	// A "+" is a space to one and itself to the other.
	for _, decode := range []func(string) (string, error){url.QueryUnescape, url.PathUnescape} {
		plain, err := decode(value)
		if err != nil {
			continue
		}
		coded := url.QueryEscape(plain)
		out = append(out, plain)
		for _, form := range []string{coded, strings.ReplaceAll(coded, "+", "%20")} {
			for _, written := range []string{form, escaped.ReplaceAllStringFunc(form, strings.ToLower)} {
				out = append(out, written, slash.Replace(written))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
