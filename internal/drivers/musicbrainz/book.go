package musicbrainz

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	// bookLimit is how many releases a search for books returns.
	bookLimit = 25
	// bookKinds keeps a search to releases that are read or played.
	bookKinds = `(secondarytype:"audio drama" OR secondarytype:audiobook OR secondarytype:spokenword)`
	// dataTrack is MusicBrainz' title for the data part of an enhanced CD.
	dataTrack = "[data track]"
	bookIn    = "artist-credits recordings release-groups artist-rels series-rels recording-level-rels release-group-level-rels labels"
)

// ErrAnswer means an answer about books that cannot be read, or names none.
var ErrAnswer = errors.New("the answer of MusicBrainz cannot be read")

var (
	// errBookQuery means a search for books without author and title.
	errBookQuery = errors.New("a search needs author or title")
	// errNoTitle means an answer that is not about a release.
	errNoTitle = fmt.Errorf("%w: it names no title", ErrAnswer)
	// errNoList means an answer that is not one to a search.
	errNoList = errors.New("no list of releases")
)

// narratorHints are what a credit writes between authors and narrators:
// "Ann Lee read by Bob Ray".
var narratorHints = []string{"read by", "narrated by", "gelesen von", "gesprochen von"}

// audibleLanguages names MusicBrainz' languages (ISO 639-3) as Audible does,
// which is how a book has them. Others, "mul" and "zxx" too, have no name.
var audibleLanguages = map[string]string{
	"dan": "danish", "deu": "german", "eng": "english", "fin": "finnish", "fra": "french",
	"ita": "italian", "jpn": "japanese", "nld": "dutch", "nor": "norwegian", "pol": "polish",
	"por": "portuguese", "rus": "russian", "spa": "spanish", "swe": "swedish", "tur": "turkish",
}

// SearchBooks finds releases of audiobooks and audio dramas by author, title
// or both, in MusicBrainz' order, best first.
func (c *Client) SearchBooks(ctx context.Context, author, title string) ([]model.BookHit, error) {
	author, title = strings.TrimSpace(author), strings.TrimSpace(title)
	var terms []string
	if title != "" {
		terms = append(terms, "release:"+phrase(title))
	}
	if author != "" {
		terms = append(terms, "artist:"+phrase(author))
	}
	if len(terms) == 0 {
		return nil, errBookQuery
	}

	query := strings.Join(append(terms, bookKinds), " AND ")
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(bookLimit)}, "fmt": {"json"}}
	data, err := c.get(ctx, c.base+"/release?"+values.Encode())
	if err != nil {
		return nil, fmt.Errorf("search books %s: %w", query, err)
	}
	hits, err := bookHits(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAnswer, err)
	}
	return hits, nil
}

// bookFields is what a release says of a book, in a search and by itself.
type bookFields struct {
	Title   string   `json:"title"`
	Date    string   `json:"date"` // "2004-10-04", "2004-10", "2004" or ""
	Credits []credit `json:"artist-credit"`
	Text    struct {
		Language string `json:"language"`
	} `json:"text-representation"`
	Labels []struct {
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
	} `json:"label-info"` // only when asked for, and in a search
}

// noLabel is MusicBrainz' label for a release without one.
const noLabel = "[no label]"

// publisher is the first label of a release.
func (f bookFields) publisher() string {
	for _, one := range f.Labels {
		if name := strings.TrimSpace(one.Label.Name); name != "" && name != noLabel {
			return name
		}
	}
	return ""
}

func (f bookFields) book() model.Book {
	out := model.Book{Title: strings.TrimSpace(f.Title), Date: f.Date, Language: audibleLanguages[f.Text.Language], Publisher: f.publisher()}

	// Everyone after the hint reads: "A & B, read by C & D".
	narrating := false
	for _, c := range f.Credits {
		if narrating {
			out.Narrators = appendName(out.Narrators, c.Name)
		} else {
			out.Authors = appendName(out.Authors, c.Name)
		}
		join := strings.ToLower(c.Join)
		narrating = narrating || slices.ContainsFunc(narratorHints, func(hint string) bool { return strings.Contains(join, hint) })
	}
	return out
}

// appendName adds a person who is not yet named.
func appendName(names []string, name string) []string {
	if name = strings.TrimSpace(name); name == "" || slices.Contains(names, name) {
		return names
	}
	return append(names, name)
}

// bookHits reads a search: what every search has (see candidates), and of each
// release what a book has besides.
func bookHits(data []byte) ([]model.BookHit, error) {
	releases, err := candidates(data)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Releases []bookFields `json:"releases"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("read search: %w", err)
	}
	// "releases": [] is nothing found; no list at all is another answer.
	if answer.Releases == nil {
		return nil, errNoList
	}

	out := make([]model.BookHit, 0, len(releases))
	for i, r := range releases {
		out = append(out, model.BookHit{Book: answer.Releases[i].book(), ID: r.ReleaseID, Country: r.Country, Format: r.Format, Tracks: r.Tracks})
	}
	return out, nil
}

// relation links a release, or a part of it, to a person or a series.
type relation struct {
	Type       string   `json:"type"`
	Attributes []string `json:"attributes"`
	Credited   string   `json:"target-credit"` // the name used here, mostly ""
	Artist     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
	Series struct {
		Name string `json:"name"`
	} `json:"series"`
	Values struct {
		Number string `json:"number"`
	} `json:"attribute-values"`
}

// bookTrack is a track as far as a book needs it.
type bookTrack struct {
	Title     string `json:"title"`
	Length    int64  `json:"length"` // ms; null if unknown
	Recording struct {
		Video     bool       `json:"video"`
		Relations []relation `json:"relations"`
	} `json:"recording"`
}

// bookRelease is a release as far as a book needs it.
type bookRelease struct {
	bookFields
	Relations []relation `json:"relations"`
	Group     struct {
		ID        string     `json:"id"`
		Relations []relation `json:"relations"`
	} `json:"release-group"`
	Media []struct {
		Format string      `json:"format"`
		Pregap *bookTrack  `json:"pregap"` // hidden before the first track
		Tracks []bookTrack `json:"tracks"`
	} `json:"media"`
}

// video says whether a medium of this format is one for pictures.
func video(format string) bool {
	return strings.Contains(format, "DVD") || strings.Contains(format, "Blu-ray")
}

// tracks are those of all media that can be files, by the rule of
// wrkit.audioTracks, which takes wrtag's types and is not exported: no DVD or
// Blu-ray, no video, no data track.
func (r bookRelease) tracks() []bookTrack {
	var out []bookTrack
	for _, m := range r.Media {
		if video(m.Format) {
			continue
		}
		all := m.Tracks
		if m.Pregap != nil {
			all = append([]bookTrack{*m.Pregap}, all...)
		}
		for _, t := range all {
			if !t.Recording.Video && t.Title != dataTrack {
				out = append(out, t)
			}
		}
	}
	return out
}

// Book reads a release as a book, its tracks as possible chapters. Without the
// length of every track there are no chapters and no length. id is as in
// Release, and as there the answer may have another ID: of merged releases.
//
// The book has no ASIN: that of MusicBrainz is of Amazon's CDs, not of Audible.
// It has no cover either: that lies in the Cover Art Archive, under id or
// under the ID of the release group, which comes along; "" if none is named.
func (c *Client) Book(ctx context.Context, id string) (model.Book, model.BookChapters, string, error) {
	id, ok := ReleaseID(id)
	if !ok {
		return model.Book{}, model.BookChapters{}, "", fmt.Errorf("%w: %q", ErrID, id)
	}

	query := url.Values{"fmt": {"json"}, "inc": {bookIn}}
	data, err := c.get(ctx, c.base+"/release/"+id+"?"+query.Encode())
	if err != nil {
		return model.Book{}, model.BookChapters{}, "", fmt.Errorf("book %s: %w", id, err)
	}
	var release bookRelease
	if err := json.Unmarshal(data, &release); err != nil {
		return model.Book{}, model.BookChapters{}, "", fmt.Errorf("read book %s: %w: %w", id, ErrAnswer, err)
	}
	if strings.TrimSpace(release.Title) == "" {
		return model.Book{}, model.BookChapters{}, "", fmt.Errorf("book %s: %w", id, errNoTitle)
	}

	book, chapters := release.book(), release.chapters()
	book.Narrators, book.Series, book.Length = release.narrators(book.Narrators), release.series(), chapters.Length

	group := release.Group.ID
	if !model.ValidMBID(group) {
		group = ""
	}
	return book, chapters, group, nil
}

// narrators adds to those of the credit whoever speaks on the release or on
// one of its recordings.
func (r bookRelease) narrators(names []string) []string {
	relations := slices.Clone(r.Relations)
	for _, t := range r.tracks() {
		relations = append(relations, t.Recording.Relations...)
	}

	// An artist counts once, by the name the credit has for him.
	credited, named := map[string]string{}, map[string]bool{} // by artist ID
	for _, c := range r.Credits {
		if id, name := c.Artist.ID, strings.TrimSpace(c.Name); id != "" {
			credited[id], named[id] = name, slices.Contains(names, name)
		}
	}

	for _, rel := range relations {
		id := rel.Artist.ID
		if rel.Type != "vocal" || !slices.Contains(rel.Attributes, "spoken vocals") || named[id] {
			continue
		}
		names = appendName(names, cmp.Or(credited[id], rel.Credited, rel.Artist.Name))
		named[id] = id != "" // without an ID only the name tells
	}
	return names
}

// series are those the release group is part of, else those of the release.
func (r bookRelease) series() []model.BookSeries {
	for _, relations := range [][]relation{r.Group.Relations, r.Relations} {
		var out []model.BookSeries
		for _, rel := range relations {
			if rel.Type == "part of" && rel.Series.Name != "" {
				out = append(out, model.BookSeries{Name: strings.TrimSpace(rel.Series.Name), Part: strings.TrimSpace(rel.Values.Number)})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// chapters makes each of the tracks one; each begins where those before it
// end. One unknown length leaves none, and so does a disc without tracks.
func (r bookRelease) chapters() model.BookChapters {
	for _, m := range r.Media {
		if len(m.Tracks) == 0 && !video(m.Format) {
			return model.BookChapters{}
		}
	}

	var out model.BookChapters
	for _, t := range r.tracks() {
		if t.Length <= 0 {
			return model.BookChapters{}
		}
		out.Chapters = append(out.Chapters, model.Chapter{Start: out.Length, Title: strings.TrimSpace(t.Title)})
		out.Length += time.Duration(t.Length) * time.Millisecond
	}
	return out
}
