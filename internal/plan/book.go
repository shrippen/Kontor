package plan

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

const bookExt = ".m4b"

// Tags audiobookshelf reads, by the names TagLib has for their items.
const (
	tagDescItem    = "PODCASTDESC" // "desc", for any kind of file
	tagDescription = "DESCRIPTION"
	tagShow        = "TVSHOW"
	tagEpisode     = "TVEPISODEID"
	tagGrouping    = "GROUPING"
	tagMovement    = "MVNM"
	tagMovementNo  = "MVIN"
	tagPart        = "PART"
	// Other names for subtitle and publisher that audiobookshelf reads
	// (server/utils/prober.js). TagLib calls the ID3 frame TPUB "LABEL".
	tagSubtitleFrame  = "TIT3"
	tagPublisherFrame = "TPUB"
)

// Where audiobookshelf looks for the series of a book and its part, the first
// that is there counts. ReadBook reads these, BookTags clears them.
var (
	seriesTags = []string{model.TagSeries, tagShow, tagMovement, tagGrouping}
	partTags   = []string{model.TagSeriesPart, tagEpisode, tagMovementNo, tagPart}
)

// BookFiles is where a book comes from and where it goes.
type BookFiles struct {
	Track   model.Track // the finished m4b: joined in RootWork, or a file of Folder
	Sum     string      // hash of the m4b
	Path    string      // of the m4b, below the library
	Folder  string      // in the inbox
	Held    []Held      // every file of Folder, subfolders included, whatever it is
	Sides   []Side      // files of Folder that come along, such as its cover
	Written []Written   // new files, such as a cover that was fetched
	// Was is what the tags of the m4b say of the book (ReadBook): a field only
	// Was has is emptied in the file. Zero: what the book lacks stays there.
	Was model.Book
}

// Book takes an audiobook into its library (G-04, G-06): the m4b with the
// tags of the book, desc.txt, reader.txt and the cover. Then the whole inbox
// folder goes to the trash, as the m4b holds what its files did:
//
//	work/7/book.m4b ───────────► library/Ann/2020 - Fog {Bob}/Fog.m4b (tagged)
//	inbox/Fog/{1.mp3,2.mp3,…} ─► trash/…-inbox/Fog/{1.mp3,2.mp3,…}
//
// Reverse needs no file of the work folder.
func Book(book model.Book, from BookFiles, now time.Time) (model.Change, error) {
	if root := from.Track.Place.Root; root != model.RootWork && root != model.RootInbox {
		return model.Change{}, fmt.Errorf("%w: a book from %s", ErrPlan, from.Track.Place)
	}
	if path.Ext(from.Path) != bookExt {
		return model.Change{}, fmt.Errorf("%w: a book is one %s, not %q", ErrPlan, bookExt, from.Path)
	}
	if len(from.Held) == 0 {
		return model.Change{}, fmt.Errorf("%w: no files in %q", ErrPlan, from.Folder)
	}

	wish := Wish{Track: from.Track, Sum: from.Sum, Path: from.Path, Tags: BookTags(book)}
	maps.Copy(wish.Tags, emptied(from.Was, book))
	keepOthers(wish.Tags, from.Track.Tags, from.Was, book, houseOthers)
	written := slices.Concat(from.Written, bookTexts(book, path.Dir(from.Path)))
	change, err := Import(book.Title, []Wish{wish}, from.Sides, written, model.ImagesKeep)
	if err != nil {
		return model.Change{}, err
	}

	// Also what the m4b has already or lacks: another program may have put it
	// there under the same name where the scan does not see it.
	m4b := &change.Steps[0]
	for name, values := range wish.Tags {
		m4b.Before[name], m4b.After[name] = from.Track.Tags[name], values
	}

	folder := path.Clean(from.Folder)
	gone := shelving(folder, []Part{{To: InTrash(folder, now), Held: from.Held}})
	change.Steps = append(change.Steps, gone.Steps...)
	if !Cleared(change) {
		return model.Change{}, fmt.Errorf("%w: the book copies a file that is not among those of %q", ErrPlan, folder)
	}
	return change, nil
}

// bookTexts are the text files of a book, for what is known of it.
func bookTexts(book model.Book, folder string) []Written {
	var out []Written
	add := func(name, text string) {
		if text != "" {
			out = append(out, Written{Path: path.Join(folder, name), Content: text + "\n"})
		}
	}
	add(model.BookDesc, book.Description)
	add(model.BookReader, strings.Join(book.Narrators, model.PeopleSep))
	return out
}

// BookTags are the tags of an m4b as audiobookshelf reads them. What is not
// known of the book stays as the file has it, except for the series: a book
// without one is in none.
func BookTags(book model.Book) model.Tags {
	authors := strings.Join(book.Authors, model.PeopleSep)
	out := model.Tags{}
	for name, value := range map[string]string{
		model.TagTitle:       book.Title,
		model.TagAlbum:       book.Title,
		model.TagArtist:      authors,
		model.TagAlbumArtist: authors,
		model.TagComposer:    strings.Join(book.Narrators, model.PeopleSep),
		model.TagDate:        bookYear(book.Date),
		model.TagASIN:        book.ASIN,
		model.TagLanguage:    book.Language,
		model.TagSubtitle:    book.Subtitle,
		model.TagPublisher:   book.Publisher,
		tagDescItem:          book.Description,
	} {
		if value != "" {
			out[name] = []string{value}
		}
	}
	// Both are "description" to audiobookshelf.
	if book.Description != "" {
		out[tagDescription] = nil
	}
	if book.Subtitle != "" {
		out[tagSubtitleFrame] = nil
	}
	if book.Publisher != "" {
		out[tagPublisherFrame], out[model.TagLabel] = nil, nil
	}

	// Read as series or part where those are missing.
	for _, name := range slices.Concat(seriesTags, partTags) {
		out[name] = nil
	}
	if len(book.Series) == 0 {
		return out
	}
	out[model.TagSeries] = []string{book.Series[0].Name}
	if part := book.Series[0].Part; part != "" {
		out[model.TagSeriesPart] = []string{part}
	}
	return out
}

// emptied removes the tags of the fields a book had and shall not have, and
// those ReadBook would read in their place.
func emptied(was, now model.Book) model.Tags {
	instead := map[string][]string{model.TagASIN: {tagAudibleASIN}, tagDescItem: {tagDescription, tagComment},
		model.TagSubtitle: {tagSubtitleFrame}, model.TagPublisher: {tagPublisherFrame, model.TagLabel}}
	out, tags := model.Tags{}, BookTags(now)
	for name := range BookTags(was) {
		if _, stays := tags[name]; stays {
			continue
		}
		for _, gone := range append(instead[name], name) {
			out[gone] = nil
		}
	}
	return out
}

// bookYear cuts "2021-05-24" to its year: audiobookshelf would show the
// whole date as the year.
func bookYear(date string) string {
	year, _, _ := strings.Cut(date, "-")
	return year
}

// unitDepth is how deep in the inbox the folder of a book lies:
// "auto/Audiobooks/Fog".
const unitDepth = 3

// Drained is the inbox folder a book comes from, and the files the import
// moves to the trash, by their names below it. That all of them lie in its CD1
// does not make CD1 the book: a CD2 may come yet.
func Drained(change model.Change) (folder string, names []string) {
	parts := strings.Split(change.Source(), "/")
	folder = path.Join(parts[:min(len(parts), unitDepth)]...)
	for _, step := range change.Steps {
		if Clearing(step) {
			names = append(names, strings.TrimPrefix(step.From.Rel, folder+"/"))
		}
	}
	return folder, names
}
