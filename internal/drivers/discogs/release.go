package discogs

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

// release is what Kontor reads of Discogs' answer.
type release struct {
	Title    string   `json:"title"`
	Artists  []artist `json:"artists"`
	Country  string   `json:"country"`
	Released string   `json:"released"` // 1987, 1987-05-00
	Labels   []struct {
		Name          string `json:"name"`
		CatalogNumber string `json:"catno"`
	} `json:"labels"`
	Formats []struct {
		Name         string   `json:"name"`
		Quantity     string   `json:"qty"`
		Descriptions []string `json:"descriptions"`
	} `json:"formats"`
	Identifiers []struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"identifiers"`
	Tracklist []track `json:"tracklist"`
}

type artist struct {
	Name     string `json:"name"`
	Credited string `json:"anv"` // as printed, if that differs
	Join     string `json:"join"`
}

type track struct {
	Position string   `json:"position"`
	Kind     string   `json:"type_"`
	Title    string   `json:"title"`
	Duration string   `json:"duration"`
	Artists  []artist `json:"artists"`
	Parts    []track  `json:"sub_tracks"`
}

// Formats that are no single medium.
const (
	formatFile = "File"
	formatBox  = "Box Set"
	formatAll  = "All Media"
)

// barcode is one as shops print it, without notes.
var barcode = regexp.MustCompile(`^\d[\d -]{6,}\d$`)

// The kinds of a line in a tracklist; a heading is no track.
const (
	kindTrack = "track"
	kindIndex = "index"
)

const (
	typeBarcode = "Barcode"
	// noNumber stands for a missing catalogue number.
	noNumber = "none"
	// maxDiscs keeps a wrong quantity from making thousands.
	maxDiscs = 200
)

// draft puts the release in Kontor's words. All tracks are on the first
// disc: Discogs numbers them too freely to part them.
func (r release) draft() model.Draft {
	d := model.Draft{Title: r.Title, Artist: credit(r.Artists), Date: r.Released, Country: countries[r.Country]}
	if len(r.Labels) > 0 {
		d.Label = plain(r.Labels[0].Name)
		if number := r.Labels[0].CatalogNumber; number != noNumber {
			d.CatalogNumber = number
		}
	}
	for _, id := range r.Identifiers {
		if id.Type == typeBarcode && !barcode.MatchString(d.Barcode) {
			d.Barcode = id.Value // Discogs lists scans with notes beside the plain digits
		}
	}
	d.Kind, d.Secondary, d.Discs = r.media()

	if len(d.Discs) == 0 {
		d.Discs = []model.DraftDisc{{}}
	}
	d.Discs[0].Tracks = tracks(r.Tracklist, d.Artist)
	return d
}

// media reads the kinds and discs from the formats, e.g. 2 x Vinyl with the
// descriptions LP, Album.
func (r release) media() (kind string, secondary []string, discs []model.DraftDisc) {
	for _, f := range r.Formats {
		count, _ := strconv.Atoi(f.Quantity)
		switch f.Name {
		case formatFile:
			count = 1 // it counts the files
		case formatBox, formatAll:
			count = 0 // it says what holds the media listed beside it
		default:
			count = max(count, 1)
		}
		for range min(count, maxDiscs-len(discs)) {
			discs = append(discs, model.DraftDisc{Format: medium(f.Name, f.Descriptions)})
		}
		for _, text := range f.Descriptions {
			kind = cmp.Or(kind, kinds[text])
			if more := secondaries[text]; more != "" && !slices.Contains(secondary, more) {
				secondary = append(secondary, more)
			}
		}
	}
	return kind, secondary, discs
}

// medium is MusicBrainz' name of a format.
func medium(name string, descriptions []string) string {
	if name == "Vinyl" {
		for _, size := range []string{`7"`, `10"`, `12"`} {
			if slices.Contains(descriptions, size) {
				return size + " Vinyl"
			}
		}
		if slices.Contains(descriptions, "LP") {
			return `12" Vinyl`
		}
	}
	return cmp.Or(media[name], name)
}

func tracks(list []track, album string) []model.DraftTrack {
	var out []model.DraftTrack
	for _, t := range list {
		// A work with parts is one track if it has a position itself, else
		// its parts are.
		if t.Kind == kindIndex && t.Position == "" && len(t.Parts) > 0 {
			out = append(out, tracks(t.Parts, album)...)
			continue
		}
		if t.Kind != kindTrack && t.Kind != kindIndex {
			continue
		}
		out = append(out, model.DraftTrack{Number: t.Position, Title: t.Title, Artist: cmp.Or(credit(t.Artists), album), Length: length(t.Duration)})
	}
	return out
}

// credit joins the names as printed: "Ann & Bo", "Ann, Bo".
func credit(artists []artist) string {
	var out strings.Builder
	for i, a := range artists {
		out.WriteString(plain(cmp.Or(a.Credited, a.Name)))
		switch {
		case i == len(artists)-1:
		case a.Join == "" || a.Join == ",":
			out.WriteString(", ")
		default:
			out.WriteString(" " + a.Join + " ")
		}
	}
	if out.String() == "Various" {
		return "Various Artists"
	}
	return out.String()
}

// number tells names apart at Discogs: "Ann (2)".
var number = regexp.MustCompile(` \(\d+\)$`)

func plain(name string) string { return number.ReplaceAllString(name, "") }

// length reads 1:02:03 or 3:45; 0 if it is neither.
func length(text string) time.Duration {
	var seconds int
	for _, part := range strings.Split(text, ":") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0
		}
		seconds = seconds*60 + n
	}
	return time.Duration(seconds) * time.Second
}

// What Discogs calls a thing, and MusicBrainz.
var (
	kinds = map[string]string{"Album": model.KindAlbum, "Mini-Album": model.KindAlbum, "LP": model.KindAlbum, "Single": model.KindSingle, "Maxi-Single": model.KindSingle, "EP": model.KindEP}

	secondaries = map[string]string{"Compilation": model.KindCompilation, "Mixed": "DJ-mix"}

	media = map[string]string{"CDr": "CD-R", formatFile: "Digital Media", "DVD": "DVD-Video"}

	// countries are the ones Discogs lists most, with MusicBrainz' codes for
	// Europe and the world. Others stay empty.
	countries = map[string]string{
		"Argentina": "AR", "Australia": "AU", "Austria": "AT", "Belgium": "BE", "Brazil": "BR", "Bulgaria": "BG", "Canada": "CA",
		"Chile": "CL", "China": "CN", "Colombia": "CO", "Croatia": "HR", "Czech Republic": "CZ", "Czechoslovakia": "XC", "Denmark": "DK",
		"Estonia": "EE", "Europe": "XE", "Finland": "FI", "France": "FR", "German Democratic Republic (GDR)": "XG", "Germany": "DE",
		"Greece": "GR", "Hong Kong": "HK", "Hungary": "HU", "Iceland": "IS", "India": "IN", "Indonesia": "ID", "Ireland": "IE",
		"Israel": "IL", "Italy": "IT", "Japan": "JP", "Latvia": "LV", "Lithuania": "LT", "Luxembourg": "LU", "Malaysia": "MY",
		"Mexico": "MX", "Netherlands": "NL", "New Zealand": "NZ", "Norway": "NO", "Peru": "PE", "Philippines": "PH", "Poland": "PL",
		"Portugal": "PT", "Romania": "RO", "Russia": "RU", "Serbia": "RS", "Singapore": "SG", "Slovakia": "SK", "Slovenia": "SI",
		"South Africa": "ZA", "South Korea": "KR", "Spain": "ES", "Sweden": "SE", "Switzerland": "CH", "Taiwan": "TW", "Thailand": "TH",
		"Turkey": "TR", "UK": "GB", "Ukraine": "UA", "US": "US", "USSR": "SU", "Uruguay": "UY", "Venezuela": "VE", "Worldwide": "XW",
		"Yugoslavia": "YU",
	}
)
