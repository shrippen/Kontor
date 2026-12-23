package waiting

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	various = "Various Artists"

	tagBarcode = "BARCODE"
	tagCatalog = "CATALOGNUMBER"
	tagMedia   = "MEDIA"
)

// Kinds are the primary kinds of a release at MusicBrainz, Secondary those
// that come on top.
var (
	Kinds     = []string{model.KindAlbum, model.KindSingle, model.KindEP, "Broadcast", "Other"}
	Secondary = []string{model.KindCompilation, model.KindSoundtrack, model.KindLive, model.KindRemix, "DJ-mix", "Demo", "Audiobook", "Audio drama"}
	// Formats are the usual media; MusicBrainz knows more.
	Formats = []string{"CD", "Digital Media", "Vinyl", `12" Vinyl`, `7" Vinyl`, "Cassette", "CD-R", "SACD", "DVD-Video", "Blu-ray"}
)

// leading is the number a file name begins with: "01 - ", "1-02 ", "3. ".
var leading = regexp.MustCompile(`^(\d{1,2}-)?\d{1,3}(\s*[-._]\s*|\s+)`)

// placed is a track with the disc and number it is sorted by.
type placed struct {
	disc, number int
	dir          string
	track        model.Track
}

// fromFiles writes a draft from the tags, names and lengths of a folder.
func fromFiles(folder model.Folder) model.Draft {
	tracks := inOrder(folder)
	d := model.Draft{
		Title:         first(tracks, model.TagAlbum),
		Artist:        first(tracks, model.TagAlbumArtist),
		Comment:       first(tracks, model.TagAlbumComment),
		Date:          date(first(tracks, model.TagDate)),
		Country:       country(first(tracks, model.TagReleaseCountry)),
		Barcode:       digits(first(tracks, tagBarcode)),
		Label:         first(tracks, model.TagLabel),
		CatalogNumber: first(tracks, tagCatalog),
		Pictures:      pictures(folder),
	}
	d.Kind, d.Secondary = kinds(tracks)
	if d.Artist == "" {
		d.Artist = shared(tracks)
	}
	artist, title := named(path.Base(folder.Place.Rel))
	d.Artist, d.Title = cmp.Or(d.Artist, artist), cmp.Or(d.Title, title)

	for i, t := range tracks {
		if i == 0 || t.disc != tracks[i-1].disc {
			d.Discs = append(d.Discs, model.DraftDisc{Format: wrkit.Get(t.track.Tags, tagMedia), Title: wrkit.Get(t.track.Tags, model.TagDiscSubtitle)})
		}
		disc := &d.Discs[len(d.Discs)-1]
		number := t.number
		if number == 0 {
			number = len(disc.Tracks) + 1
		}
		disc.Tracks = append(disc.Tracks, model.DraftTrack{
			Number: strconv.Itoa(number), Title: titleOf(t.track), Length: t.track.Length,
			Artist: cmp.Or(wrkit.Get(t.track.Tags, model.TagArtist), d.Artist),
		})
	}
	return d
}

// inOrder sorts the tracks by disc and number. Without disc numbers each
// folder below is a disc: CD1, CD2.
func inOrder(folder model.Folder) []placed {
	var out []placed
	tagged := false
	for _, t := range folder.Tracks {
		tagged = tagged || wrkit.Get(t.Tags, model.TagDisc) != ""
		out = append(out, placed{disc: wrkit.Number(t.Tags, model.TagDisc), number: wrkit.Number(t.Tags, model.TagTrack), dir: path.Dir(t.Place.Rel), track: t})
	}
	slices.SortFunc(out, func(a, b placed) int { return strings.Compare(a.track.Place.Rel, b.track.Place.Rel) })
	if !tagged {
		for i := 1; i < len(out); i++ {
			out[i].disc = out[i-1].disc
			if out[i].dir != out[i-1].dir {
				out[i].disc++
			}
		}
	}
	slices.SortStableFunc(out, func(a, b placed) int {
		return cmp.Or(cmp.Compare(a.disc, b.disc), cmp.Compare(a.number, b.number))
	})
	return out
}

// first is the first value any track has for a tag.
func first(tracks []placed, tag string) string {
	for _, t := range tracks {
		if value := strings.TrimSpace(wrkit.Get(t.track.Tags, tag)); value != "" {
			return value
		}
	}
	return ""
}

// shared is the artist of all tracks, or that they are various.
func shared(tracks []placed) string {
	artist := first(tracks, model.TagArtist)
	for _, t := range tracks {
		if own := wrkit.Get(t.track.Tags, model.TagArtist); own != "" && own != artist {
			return various
		}
	}
	return artist
}

// named reads "Artist - Album", as most folders are called.
func named(folder string) (artist, title string) {
	artist, title, ok := strings.Cut(folder, " - ")
	if !ok {
		return "", folder
	}
	return artist, title
}

func titleOf(t model.Track) string {
	if title := wrkit.Get(t.Tags, model.TagTitle); title != "" {
		return title
	}
	name := strings.TrimSuffix(path.Base(t.Place.Rel), path.Ext(t.Place.Rel))
	return cmp.Or(leading.ReplaceAllString(name, ""), name)
}

// kinds reads "album; live" or several values, in any case.
func kinds(tracks []placed) (primary string, secondary []string) {
	if len(tracks) == 0 {
		return "", nil
	}
	for _, value := range wrkit.Values(tracks[0].track.Tags, model.TagReleaseType) {
		for _, kind := range strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == '/' }) {
			kind = strings.TrimSpace(kind)
			if known := spelled(Kinds, kind); known != "" && primary == "" {
				primary = known
			}
			if known := spelled(Secondary, kind); known != "" && !slices.Contains(secondary, known) {
				secondary = append(secondary, known)
			}
		}
	}
	return primary, secondary
}

// spelled is the name in the list, whatever the case, or "".
func spelled(list []string, name string) string {
	if i := slices.IndexFunc(list, func(known string) bool { return strings.EqualFold(known, name) }); i >= 0 {
		return list[i]
	}
	return ""
}

// pictures are the files that may be the cover, for the owner to upload.
func pictures(folder model.Folder) []string {
	var out []string
	for _, f := range folder.Others {
		if ext := strings.ToLower(path.Ext(f.Name)); ext == ".jpg" || ext == ".jpeg" || ext == ".png" {
			out = append(out, f.Name)
		}
	}
	return out
}

var (
	fullDate = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?$`)
	code     = regexp.MustCompile(`^[A-Z]{2}$`)
	barcode  = regexp.MustCompile(`^\d{8,14}$`)
)

// date keeps what is a date as far as it is known: of "2026-12-23T00:00"
// the day, of "2026-00-00" the year.
func date(text string) string {
	text = strings.TrimSpace(text)
	text = text[:min(len(text), len("2026-12-23"))]
	for _, unknown := range []string{"-00", "-00"} {
		text = strings.TrimSuffix(text, unknown)
	}
	if !fullDate.MatchString(text) {
		return ""
	}
	return text
}

func country(text string) string {
	text = strings.ToUpper(strings.TrimSpace(text))
	if !code.MatchString(text) {
		return ""
	}
	return text
}

// digits is a barcode without what shops print between its digits, or "".
func digits(text string) string {
	text = strings.NewReplacer(" ", "", "-", "").Replace(text)
	if !barcode.MatchString(text) {
		return ""
	}
	return text
}
