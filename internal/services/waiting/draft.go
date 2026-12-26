package waiting

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	various = "Various Artists"
)

// Kinds are the primary kinds of a release at MusicBrainz, Secondary those
// that come on top.
var (
	Kinds     = []string{model.KindAlbum, model.KindSingle, model.KindEP, "Broadcast", "Other"}
	Secondary = []string{model.KindCompilation, model.KindSoundtrack, model.KindLive, model.KindRemix, "DJ-mix", "Demo", "Audiobook", "Audio drama"}
	// Formats are the usual media; MusicBrainz knows more.
	Formats = []string{"CD", "Digital Media", "Vinyl", `12" Vinyl`, `7" Vinyl`, "Cassette", "CD-R", "SACD", "DVD-Video", "Blu-ray"}
)

// leading is the number a file name begins with: "01 - ", "3. ". discLeading
// has the disc before it: "1-02 ", "01.02 - ".
var (
	leading     = regexp.MustCompile(`^()(\d{1,3})(?:\s*[-._]\s*|\s+)`)
	discLeading = regexp.MustCompile(`^(\d{1,2})[-.](\d{1,3})(?:\s*[-._]\s*|\s+)`)
)

// placed is a track with the disc and number it is sorted by.
type placed struct {
	disc, number int
	dir          string
	name         string // of the file, without its number
	nameDisc     int    // the disc its name says, or 0
	track        model.Track
}

// fromFiles writes a draft from the tags, names and lengths of a folder.
func fromFiles(folder model.Folder) model.Draft {
	tracks := inOrder(folder)
	d := model.Draft{
		Title:         first(tracks, model.TagAlbum),
		Artist:        albumArtist(tracks),
		Comment:       first(tracks, model.TagAlbumComment),
		Date:          date(first(tracks, model.TagDate)),
		Country:       country(first(tracks, model.TagReleaseCountry)),
		Barcode:       digits(first(tracks, model.TagBarcode)),
		Label:         first(tracks, model.TagLabel),
		CatalogNumber: first(tracks, model.TagCatalogNumber),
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
			d.Discs = append(d.Discs, model.DraftDisc{Format: wrkit.Get(t.track.Tags, model.TagMedia), Title: wrkit.Get(t.track.Tags, model.TagDiscSubtitle)})
		}
		disc := &d.Discs[len(d.Discs)-1]
		number := t.number
		if number == 0 {
			number = len(disc.Tracks) + 1
		}
		disc.Tracks = append(disc.Tracks, model.DraftTrack{
			Number: strconv.Itoa(number), Title: cmp.Or(wrkit.Get(t.track.Tags, model.TagTitle), t.name), Length: t.track.Length,
			Artist: cmp.Or(artistOf(t), d.Artist),
		})
	}
	return d
}

// inOrder sorts the tracks by disc and number, from the tags or else the
// names. Without disc numbers in the tags each folder below is a disc (CD1,
// CD2), and each number of a disc in the names.
func inOrder(folder model.Folder) []placed {
	var out []placed
	tagged := false
	for _, t := range folder.Tracks {
		tagged = tagged || wrkit.Get(t.Tags, model.TagDisc) != ""
		out = append(out, placed{disc: wrkit.Number(t.Tags, model.TagDisc), number: wrkit.Number(t.Tags, model.TagTrack), dir: path.Dir(t.Place.Rel),
			name: strings.TrimSuffix(path.Base(t.Place.Rel), path.Ext(t.Place.Rel)), track: t})
	}
	slices.SortFunc(out, func(a, b placed) int {
		return cmp.Or(natural(a.dir, b.dir), strings.Compare(a.track.Place.Rel, b.track.Place.Rel))
	})
	for start := 0; start < len(out); {
		end := start + 1
		for end < len(out) && out[end].dir == out[start].dir {
			end++
		}
		readNumbers(out[start:end])
		start = end
	}
	slices.SortStableFunc(out, func(a, b placed) int {
		return cmp.Or(natural(a.dir, b.dir), cmp.Compare(a.nameDisc, b.nameDisc))
	})
	if !tagged {
		for i := 1; i < len(out); i++ {
			out[i].disc = out[i-1].disc
			if out[i].dir != out[i-1].dir || out[i].nameDisc != out[i-1].nameDisc {
				out[i].disc++
			}
		}
	}
	slices.SortStableFunc(out, func(a, b placed) int {
		return cmp.Or(cmp.Compare(a.disc, b.disc), cmp.Compare(a.number, b.number))
	})
	return out
}

// at is the disc and number a file name begins with.
type at struct{ disc, number int }

// readNumbers takes the numbers from the names of a folder's files. A disc
// counts first only if each name with a number has one: "03-99 Luftballons"
// beside "02-Two" is a third track. If that gives a number twice, the names
// with a disc count alone: "99 Luftballons" beside "1-01 A" and "2-01 B".
func readNumbers(tracks []placed) {
	alone := slices.ContainsFunc(tracks, func(t placed) bool { return leading.MatchString(t.name) && !discLeading.MatchString(t.name) })
	form := leading
	places := map[int]at{}
	if alone {
		places = numbered(tracks, form)
	}
	if len(places) == 0 {
		form = discLeading
		places = numbered(tracks, form)
	}
	if len(places) == 0 {
		return
	}

	var last at // the last track of the last disc
	for _, place := range places {
		if cmp.Or(cmp.Compare(place.disc, last.disc), cmp.Compare(place.number, last.number)) > 0 {
			last = place
		}
	}
	for i := range tracks {
		t := &tracks[i]
		place, ok := places[i]
		if ok {
			t.name = form.ReplaceAllString(t.name, "")
		} else {
			last.number++
			place = last
		}
		t.nameDisc, t.number = place.disc, cmp.Or(t.number, place.number)
	}
}

// numbered finds the numbers of the names, if more than half have one and
// none comes twice: "99 Luftballons" beside "Kino" is a title. A file
// without one is left out.
func numbered(tracks []placed, form *regexp.Regexp) map[int]at {
	places, seen := map[int]at{}, map[at]bool{}
	for i, t := range tracks {
		m := form.FindStringSubmatch(t.name)
		if m == nil || len(m[0]) == len(t.name) {
			continue
		}
		var place at
		place.disc, _ = strconv.Atoi(m[1]) // "" is 0
		place.number, _ = strconv.Atoi(m[2])
		if seen[place] {
			return nil
		}
		seen[place], places[i] = true, place
	}
	if len(places)*2 <= len(tracks) {
		return nil
	}
	return places
}

// digitRun is a number within a name.
var digitRun = regexp.MustCompile(`\d+`)

// natural compares names with their numbers as numbers: CD2 before CD10. It
// is not natcmp, which puts "CD1" before "CD 2" and sorts digits before "-".
func natural(a, b string) int {
	const width = 12
	pad := func(name string) string {
		return digitRun.ReplaceAllStringFunc(name, func(n string) string { return strings.Repeat("0", max(width-len(n), 0)) + n })
	}
	return cmp.Or(strings.Compare(pad(a), pad(b)), strings.Compare(a, b))
}

// artistOf is the artist of a track as one name: "Ann, Bo & Cy".
func artistOf(t placed) string { return joined(wrkit.Values(t.track.Tags, model.TagArtist)) }

// albumArtist is that of the first track that has one.
func albumArtist(tracks []placed) string {
	for _, t := range tracks {
		if name := joined(wrkit.Values(t.track.Tags, model.TagAlbumArtist)); name != "" {
			return name
		}
	}
	return ""
}

// joined writes names as one: "Ann, Bo & Cy".
func joined(values []string) string {
	var names []string
	for _, value := range values {
		if name := strings.TrimSpace(value); name != "" {
			names = append(names, name)
		}
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " & " + names[last]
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
	artist := ""
	for _, t := range tracks {
		own := artistOf(t)
		if own != "" && artist != "" && own != artist {
			return various
		}
		artist = cmp.Or(artist, own)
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
	code    = regexp.MustCompile(`^[A-Z]{2}$`)
	barcode = regexp.MustCompile(`^\d{8,14}$`)
)

// date keeps what is a date as far as it is known: of "2026-12-23T00:00"
// the day, of "2026-00-00" the year.
func date(text string) string {
	text = strings.TrimSpace(text)
	text = text[:min(len(text), len("2026-12-23"))]
	for _, unknown := range []string{"-00", "-00"} {
		text = strings.TrimSuffix(text, unknown)
	}
	for _, format := range []string{"2006", "2006-01", model.DateFormat} {
		if _, err := time.Parse(format, text); err == nil && !strings.HasPrefix(text, "0000") {
			return text
		}
	}
	return ""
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
