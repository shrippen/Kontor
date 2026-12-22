package musicbrainz

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"kontor/internal/model"
)

// tagBandcamp holds the address of the album page, the others an ID.
const tagBandcamp = "BANDCAMP_ALBUM_ID"

// albumPage is how a service addresses an album, in old and new spellings.
type albumPage struct {
	tag  string // as beets names its field
	host *regexp.Regexp
	path *regexp.Regexp // its group is the value
}

// albumPages leave out artist, label, master, track and search pages.
var albumPages = []albumPage{
	{"DISCOGS_ALBUMID", regexp.MustCompile(`^(www\.)?discogs\.com$`),
		// /release/1-Title, /de/release/1, old: /Artist-Title/release/1
		regexp.MustCompile(`^/(?:[^/]+/)?release/(\d+)(?:-[^/]*)?$`)},
	{tagBandcamp, regexp.MustCompile(`^[a-z0-9-]+\.bandcamp\.com$`),
		regexp.MustCompile(`^(/album/[^/]+)$`)},
	{"SPOTIFY_ALBUM_ID", regexp.MustCompile(`^(open|play)\.spotify\.com$`),
		regexp.MustCompile(`^/(?:intl-[a-z]+/)?album/([0-9A-Za-z]{22})$`)},
	{"DEEZER_ALBUM_ID", regexp.MustCompile(`^(www\.)?deezer\.com$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?album/(\d+)$`)},
	{"BEATPORT_ALBUM_ID", regexp.MustCompile(`^((www|pro|classic)\.)?beatport\.com$`),
		regexp.MustCompile(`^/(?:[a-z]{2}/)?release/[^/]+/(\d+)$`)},
	{"TIDAL_ALBUM_ID", regexp.MustCompile(`^((www|listen|store)\.)?tidal\.com$`),
		// /u ends a shared link
		regexp.MustCompile(`^/(?:browse/|[a-z]{2}/)?album/(\d+)(?:/u)?$`)},
}

// linkTags reads what other services call the release from its URL
// relations. Per service the first that has not ended counts.
func linkTags(data []byte) (model.Tags, error) {
	var release struct {
		Relations []struct {
			Ended bool `json:"ended"`
			URL   struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return nil, err
	}

	tags := model.Tags{}
	for _, relation := range release.Relations {
		if relation.Ended {
			continue
		}
		tag, value, ok := albumLink(relation.URL.Resource)
		if _, taken := tags[tag]; ok && !taken {
			tags[tag] = []string{value}
		}
	}
	return tags, nil
}

// albumLink reads an address, e.g. https://www.deezer.com/de/album/12 is
// DEEZER_ALBUM_ID 12; ok is false for anything but an album's page.
func albumLink(address string) (tag, value string, ok bool) {
	link, err := url.Parse(address)
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") {
		return "", "", false
	}

	host := strings.ToLower(link.Host)
	path := strings.TrimSuffix(link.EscapedPath(), "/")
	for _, page := range albumPages {
		if !page.host.MatchString(host) {
			continue
		}
		found := page.path.FindStringSubmatch(path)
		if found == nil {
			return "", "", false
		}
		if page.tag == tagBandcamp {
			return page.tag, "https://" + host + found[1], true
		}
		return page.tag, found[1], true
	}
	return "", "", false
}
