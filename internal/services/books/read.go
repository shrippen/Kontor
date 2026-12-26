package books

import (
	"cmp"
	"context"
	"log/slog"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// mp4 are the files whose chapters are read in a book of several files too;
// of the many mp3 of a book each is a chapter.
var mp4 = []string{".m4b", ".m4a"}

// read sums a book up from its files. What cannot be read is left out and
// tried again by the next scan; an error ends the scan.
func (s *Service) read(ctx context.Context, lib *shelf, place model.Place, list []model.File) (model.BookEntry, error) {
	found, err := scan.Read(lib.Folders, place, list)
	if err != nil {
		return model.BookEntry{}, err
	}
	inOrder(found.Tracks)
	silent := withoutSilence(lib, found.Tracks)

	book := described(found)
	book.Again = book.Again || silent != nil
	r := reader{lib: lib, found: found, book: &book}
	r.texts()
	r.cover()
	err = r.chapters(ctx, s.chapters)
	return book, err
}

// withoutSilence takes from the length of each mp3 the silence its encoder
// added, as the joined m4b has none: in a book of 100 files it comes to
// seconds, and the chapters would begin too late. It returns the last error;
// that file keeps its length.
func withoutSilence(lib *shelf, tracks []model.Track) (failed error) {
	for i, track := range tracks {
		if !readable(track) {
			continue
		}
		silence, err := scan.Silence(lib.Folders, track)
		if err != nil {
			slog.Warn("read the silence of an mp3", "library", lib.Name, "file", track.Place.Rel, "err", err)
			failed = err
			continue
		}
		tracks[i].Length = max(track.Length-silence, 0)
	}
	return failed
}

// described is what the files and the folder say of a book. Its tags are
// those of the first file that can be read.
func described(found model.Folder) model.BookEntry {
	var tags model.Tags
	if first := slices.IndexFunc(found.Tracks, readable); first >= 0 {
		tags = found.Tracks[first].Tags
	}

	out := model.BookEntry{Book: plan.ReadBook(tags), Folder: found.Place.Rel, Audio: len(found.Tracks), Said: saidOf(found.Tracks)}
	for _, track := range found.Tracks {
		out.Length += track.Length
		if !readable(track) {
			out.Broken++
			out.Again = true
		}
		format := strings.ToLower(strings.TrimPrefix(path.Ext(track.Place.Rel), "."))
		if out.Format != "" && out.Format != format {
			format = model.CodecMixed
		}
		out.Format = format
		said := saidBy(track)
		out.Files = append(out.Files, model.BookFile{Problem: track.Problem, Said: &said,
			File: model.File{Name: below(found, track), Size: track.Size, Changed: track.Changed}})
	}
	for _, file := range found.Others {
		out.Files = append(out.Files, model.BookFile{File: file})
	}

	// The title of one of many files is that of a chapter.
	if out.Title == "" && len(found.Tracks) == 1 {
		out.Title = wrkit.Get(tags, model.TagTitle)
	}
	out.AuthorFrom, out.TitleFrom = model.FromTags, model.FromTags
	if len(out.Authors) == 0 {
		out.AuthorFrom = model.FromFolder
	}
	if out.Title == "" {
		out.TitleFrom = model.FromFolder
	}
	out.Title = cmp.Or(out.Title, path.Base(out.Folder))
	// "Author/Title", "Author/Series/Title"; the inbox has no such order.
	inLibrary := found.Place.Root == model.RootLibrary
	if author, _, ok := strings.Cut(out.Folder, "/"); ok && inLibrary && len(out.Authors) == 0 {
		out.Authors = []string{author}
	}
	return out
}

// saidOf is what the files name that can be read, each book once; never nil.
func saidOf(tracks []model.Track) []model.BookSaid {
	out := []model.BookSaid{}
	for _, track := range tracks {
		said := saidBy(track)
		if readable(track) && !slices.ContainsFunc(out, func(one model.BookSaid) bool { return reflect.DeepEqual(one, said) }) {
			out = append(out, said)
		}
	}
	return out
}

func readable(track model.Track) bool { return track.Problem == "" }

// below is the name of a file in the folder of its book: "CD1/01.mp3".
func below(found model.Folder, track model.Track) string {
	if found.Place.Rel == "." {
		return track.Place.Rel
	}
	return strings.TrimPrefix(track.Place.Rel, found.Place.Rel+"/")
}

// reader adds to a book what lies beside its tags.
type reader struct {
	lib   *shelf
	found model.Folder
	book  *model.BookEntry
}

func (r reader) at(name string) model.Place {
	return model.Place{Root: r.found.Place.Root, Rel: path.Join(r.found.Place.Rel, name)}
}

// failed notes that a part of the book is missing.
func (r reader) failed(what string, place model.Place, err error) {
	slog.Warn("a book is read in part", "library", r.lib.Name, "file", place.Rel, "missing", what, "err", err)
	r.book.Again = true
}

// texts takes the description and the narrators from desc.txt and reader.txt,
// which go before the tags as in audiobookshelf.
func (r reader) texts() {
	for _, file := range r.found.Others {
		name := strings.ToLower(file.Name)
		if name != model.BookDesc && name != model.BookReader {
			continue
		}
		text, form, err := scan.Text(r.lib.Folders, r.at(file.Name))
		if err != nil {
			r.failed(name, r.at(file.Name), err)
			continue
		}
		if name == model.BookDesc {
			r.book.DescOther = form == scan.TextOther
		}
		if text == "" {
			continue
		}
		if name == model.BookDesc {
			r.book.Description = text
		} else {
			r.book.Narrators = plan.SplitPeople([]string{text})
		}
	}
}

// cover takes the first picture that can be shown: cover.jpg, one in a file,
// any other beside them.
func (r reader) cover() {
	var named, inside, others []string
	for _, file := range r.found.Others {
		name := strings.ToLower(file.Name)
		if model.IsCover(name) {
			named = append(named, file.Name)
		} else if model.PictureExts[path.Ext(name)] {
			others = append(others, file.Name)
		}
	}
	if first := slices.IndexFunc(r.found.Tracks, func(t model.Track) bool { return t.Pictures > 0 }); first >= 0 {
		inside = append(inside, below(r.found, r.found.Tracks[first]))
	}

	for _, name := range slices.Concat(named, inside, others) {
		cover, err := scan.Cover(r.lib.Folders, r.at(name))
		if err != nil {
			r.failed("cover", r.at(name), err)
			continue
		}
		if cover.Color != "" {
			r.book.Color, r.book.Thumb, r.book.CoverFrom = cover.Color, cover.Thumb, name
			return
		}
	}
}

// chapters puts the chapters of the files one after the other. In a book of
// several files one without chapters is a chapter itself:
//
//	1.m4b (0:00 Fog, 0:40 Sea), 2.mp3 ─► 0:00 Fog, 0:40 Sea, 1:10 2
func (r reader) chapters(ctx context.Context, from ChapterReader) error {
	several := len(r.found.Tracks) > 1
	var start time.Duration
	for _, track := range r.found.Tracks {
		var inside []model.Chapter
		if readable(track) && (!several || slices.Contains(mp4, strings.ToLower(path.Ext(track.Place.Rel)))) {
			inside = r.inside(ctx, from, track.Place)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(inside) == 0 && several {
			inside = []model.Chapter{{Title: r.nameOf(track)}}
		}
		for _, chapter := range inside {
			r.book.Chapters = append(r.book.Chapters, model.Chapter{Start: start + chapter.Start, Title: chapter.Title})
		}
		start += track.Length
	}
	return nil
}

// inside reads the chapters of one file.
func (r reader) inside(ctx context.Context, from ChapterReader, place model.Place) []model.Chapter {
	if from == nil {
		r.book.Unchaptered = true
		return nil
	}
	file, err := r.lib.Folders.Abs(place)
	if err != nil {
		r.failed("chapters", place, err)
		return nil
	}
	chapters, err := from.Chapters(ctx, file)
	if err != nil && ctx.Err() == nil {
		r.failed("chapters", place, err)
	}
	return chapters
}

// nameOf names a file as a chapter: by its title, unless that is the book's.
func (r reader) nameOf(track model.Track) string {
	title := wrkit.Get(track.Tags, model.TagTitle)
	if title != "" && title != r.book.Title {
		return title
	}
	return strings.TrimSuffix(path.Base(track.Place.Rel), path.Ext(track.Place.Rel))
}
