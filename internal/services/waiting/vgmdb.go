package waiting

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

// VGMdb lets no program read its pages, so the owner's browser does: a
// bookmarklet (web/static/lesezeichen.js) hands over what the page of an
// album shows (H-03).
const (
	placeVGMdb = "VGMdb"
	hostVGMdb  = "vgmdb.net"

	// maxLists is how many languages of a page are kept.
	maxLists = 10
	// maxDiscs keeps a wrong page from making thousands.
	maxDiscs = 200
)

// The rows of VGMdb's table.
const (
	rowCatalog   = "Catalog Number"
	rowBarcode   = "Barcode"
	rowDate      = "Release Date"
	rowMedia     = "Media Format"
	rowLabel     = "Label"
	rowPublisher = "Publisher"
	rowKind      = "Classification"
	notAny       = "N/A"
)

// albumPage is what the bookmarklet read.
type albumPage struct {
	Address string            `json:"url"`
	Titles  map[string]string `json:"titles"` // by code: en, ja, ja-Latn
	Info    map[string]string `json:"info"`   // the rows of the table
	Lists   []struct {
		Language string     `json:"language"` // English, Japanese, Romaji
		Discs    [][]string `json:"discs"`    // titles
	} `json:"lists"`
}

// languages are VGMdb's names of its codes.
var languages = map[string]string{"en": "English", "ja": "Japanese", "ja-Latn": "Romaji"}

// AddVGMdb keeps what the bookmarklet read as sources of a draft, one for
// each language.
func (s *Service) AddVGMdb(folder, data string) error {
	if _, _, err := s.known(folder); err != nil {
		return err
	}
	sources, err := fromVGMdb(data)
	if err != nil {
		return err
	}
	return s.keep(folder, placeVGMdb, sources)
}

func fromVGMdb(data string) ([]model.DraftSource, error) {
	var page albumPage
	if err := json.Unmarshal([]byte(data), &page); err != nil {
		return nil, fmt.Errorf("%w: not from the bookmarklet", ErrDraft)
	}
	address, ok := vgmdbAlbum(page.Address)
	if !ok {
		return nil, fmt.Errorf("%w: %q is no album of VGMdb", ErrDraft, page.Address)
	}

	titles := map[string]string{}
	for code, title := range page.Titles {
		titles[cmp.Or(languages[code], code)] = title
	}
	discs := map[string][][]string{}
	for _, list := range page.Lists {
		discs[list.Language] = list.Discs
	}

	var out []model.DraftSource
	for _, language := range spoken(titles, discs) {
		d := page.facts()
		d.Title = titles[language]
		for i, titles := range discs[language] {
			for len(d.Discs) <= i {
				d.Discs = append(d.Discs, model.DraftDisc{})
			}
			for j, title := range titles {
				d.Discs[i].Tracks = append(d.Discs[i].Tracks, model.DraftTrack{Number: strconv.Itoa(j + 1), Title: title})
			}
		}
		out = append(out, model.DraftSource{Place: placeVGMdb, Variant: language, Address: address, Draft: d})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no title found on the page", ErrDraft)
	}
	return out, nil
}

// spoken lists the languages that have a title or tracks, at most maxLists.
func spoken(titles map[string]string, discs map[string][][]string) []string {
	seen := map[string]bool{}
	for language, title := range titles {
		seen[language] = seen[language] || title != ""
	}
	for language, list := range discs {
		seen[language] = seen[language] || len(list) > 0
	}
	var out []string
	for language, any := range seen {
		if any && language != "" {
			out = append(out, language)
		}
	}
	slices.Sort(out)
	return out[:min(len(out), maxLists)]
}

// vgmdbAlbum is the plain address of an album's page.
func vgmdbAlbum(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() != hostVGMdb && u.Hostname() != "www."+hostVGMdb {
		return "", false
	}
	id, err := strconv.ParseUint(path.Base(u.Path), 10, 32)
	if err != nil || path.Dir(u.Path) != "/album" {
		return "", false
	}
	return fmt.Sprintf("https://%s/album/%d", hostVGMdb, id), true
}

// facts is what the table says, whatever the language.
func (p albumPage) facts() model.Draft {
	row := func(name string) string {
		text := strings.TrimSpace(p.Info[name])
		if text == notAny {
			return ""
		}
		return text
	}
	d := model.Draft{CatalogNumber: row(rowCatalog), Barcode: row(rowBarcode), Date: written(row(rowDate)), Label: cmp.Or(row(rowLabel), row(rowPublisher))}
	for _, kind := range []string{model.KindSoundtrack, model.KindLive, model.KindRemix} {
		if strings.Contains(row(rowKind), kind) {
			d.Secondary = append(d.Secondary, kind)
		}
	}
	for _, part := range strings.Split(row(rowMedia), "+") {
		count, name := 1, strings.TrimSpace(part)
		if found := counted.FindStringSubmatch(name); found != nil {
			count, _ = strconv.Atoi(found[1])
			name = found[2]
		}
		for range min(count, maxDiscs-len(d.Discs)) {
			d.Discs = append(d.Discs, model.DraftDisc{Format: cmp.Or(vgmdbMedia[name], name)})
		}
	}
	return d
}

// counted reads "2 CD".
var counted = regexp.MustCompile(`^(\d{1,2}) (.+)$`)

var vgmdbMedia = map[string]string{"Digital": "Digital Media", "DVD": "DVD-Video", "Blu-ray Disc": "Blu-ray"}

// written reads the dates of VGMdb: "Nov 20, 1999", "Nov 1999", "1999".
func written(text string) string {
	for _, form := range []struct{ from, to string }{{"Jan 2, 2006", "2006-01-02"}, {"Jan 2006", "2006-01"}, {"2006", "2006"}} {
		if at, err := time.Parse(form.from, text); err == nil {
			return at.Format(form.to)
		}
	}
	return ""
}

// Drafts lists the folders of the inbox that have a draft, the newest first.
func (s *Service) Drafts() ([]string, error) {
	names, err := s.drafts.Names()
	if err != nil {
		return nil, err
	}
	all, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		for folder := range all {
			if path.Base(folder) == name {
				out = append(out, folder)
			}
		}
	}
	return out, nil
}
