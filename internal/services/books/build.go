package books

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

var (
	// ErrChanged means the owner has seen other files than are there now.
	ErrChanged = errors.New("the folder changed since it was read; it is read again once nobody writes to it")

	errName = errors.New("the name of a file is not UTF-8, rename it")

	errEdited   = errors.New("the fields changed while the preview was made: make it again, the joined file is kept")
	errNoJoiner = errors.New("ffmpeg is missing: the files cannot be joined")
	errChapters = errors.New("the chapters taken do not fit the files any more: take their own")
	errPicture  = errors.New("the cover of Audible is not there any more: look the book up again, or take that of the files")
	errDamaged  = errors.New("the file is damaged")
	errFrayed   = errors.New("a file may lack more than its last moment")
)

// build makes the preview of a book: one m4b, joined if need be, and the plan
// that takes it in. Of the inbox and the library it only reads.
type build struct {
	s    *Service
	lib  *shelf
	book model.WaitingBook
	held []plan.Held
	// frayed are the files that lack only their last moment.
	frayed []model.Doubt
}

// preview is the job behind AskPreview, and the first half of takeSure.
func (s *Service) preview(ctx context.Context, folder string, origin model.ChangeOrigin) error {
	book, err := s.in.Waiting.Get(folder)
	if err != nil {
		return err
	}
	lib, err := s.shelf(book.Library)
	if err != nil {
		return err
	}
	b := build{s: s, lib: lib, book: book}

	// What can fail at once comes before what takes long.
	if err := b.ready(); err != nil {
		return err
	}
	to, err := b.target()
	if err != nil {
		return err
	}
	if err := b.unchanged(ctx); err != nil {
		return err
	}
	if err := b.hash(ctx); err != nil {
		return err
	}
	from, work, err := b.m4b(ctx)
	if err != nil {
		return err
	}
	from.Path, from.Folder, from.Held = to, folder, b.held
	if err := b.cover(&from); err != nil {
		return err
	}
	// Files that came while it was joined would be missing in the m4b.
	if err := b.unchanged(ctx); err != nil {
		return err
	}

	planned, err := plan.Book(book.Wanted(), from, time.Now())
	if err != nil {
		return err
	}
	planned.Doubts = b.frayed
	if planned, err = lib.Changes.Preview(planned, origin); err != nil {
		return err
	}
	late := false
	err = s.in.Waiting.Change(folder, func(now *model.WaitingBook) error {
		// The owner may have gone on typing while the files were joined, or
		// more of the files could be read.
		late = !now.SamePreview(book)
		if now.Work = work; !late {
			now.Plan = planned.ID
		}
		return nil
	})
	if err == nil && late {
		err = errEdited
	}
	return err
}

// ready makes sure the fields are complete, which may have changed since the
// preview was asked for, that the chapters taken fit the files, and that the
// program is there. A preview asked before a restart may run before the book is
// read again.
func (b build) ready() error {
	if !heard(b.book) {
		return ErrNotNow // the pass reads it again
	}
	if joins(b.book) && b.book.Chosen != nil && !chaptersFit(b.book, b.book.Chosen) {
		return errChapters
	}
	if joins(b.book) && b.s.in.Joiner == nil {
		return errNoJoiner
	}
	return fitsNew(b.book.Wanted())
}

// target is where the m4b goes in the library, which must have room for it.
func (b build) target() (string, error) {
	if err := b.lib.Changes.InboxWritable(); err != nil {
		return "", err
	}
	to, err := b.lib.Place(b.book.Wanted())
	if err != nil {
		return "", err
	}
	folder, err := b.lib.spelled(path.Dir(to))
	if err != nil {
		return "", err
	}
	to = path.Join(folder, path.Base(to))
	taken, err := scan.Taken(b.lib.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err == nil && taken {
		err = &change.TakenError{Folder: folder}
	}
	return to, err
}

// spelled writes a folder as the library has it, if only the Unicode form
// differs: else an author would get a second folder that looks the same.
func (l *shelf) spelled(folder string) (string, error) {
	out := "."
	for name := range strings.SplitSeq(folder, "/") {
		there, err := scan.Exists(l.Folders, model.Place{Root: model.RootLibrary, Rel: path.Join(out, name)})
		if err != nil {
			return "", err
		}
		if !there {
			dirs, _, odd, err := scan.Level(l.Folders, model.Place{Root: model.RootLibrary, Rel: out})
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			dirs = append(dirs, odd...) // a link may lead to a folder
			if i := slices.IndexFunc(dirs, func(dir string) bool { return model.SameFolder(dir, name) }); i >= 0 {
				name = dirs[i]
			}
		}
		out = path.Join(out, name)
	}
	return out, nil
}

// unchanged makes sure the folder holds what the page showed.
func (b build) unchanged(ctx context.Context) error {
	one := b.lib.unit(ctx, b.book.Folder)
	if one.err != nil {
		return one.err
	}
	now := one.files
	// The list keeps such a name as another: it would seem to have changed.
	if i := slices.IndexFunc(now, func(f model.File) bool { return !utf8.ValidString(f.Name) }); i >= 0 {
		return fmt.Errorf("%w: %q", errName, now[i].Name)
	}
	if !scan.Same(FilesOf(b.book), now) {
		return ErrChanged
	}
	return nil
}

func (b build) at(name string) model.Place {
	return model.Place{Root: model.RootInbox, Rel: path.Join(b.book.Folder, name)}
}

// hash reads every file of the folder, hidden ones too: all go to the trash.
func (b *build) hash(ctx context.Context) error {
	names, err := scan.Names(b.lib.Folders, b.at(""))
	if err != nil {
		return err
	}
	b.held, err = change.Sums(ctx, b.lib.Folders, b.at(""), names)
	return err
}

func (b build) sumOf(name string) string {
	i := slices.IndexFunc(b.held, func(h plan.Held) bool { return h.Name == name })
	if i < 0 {
		return ""
	}
	return b.held[i].Sum
}

// m4b is the finished file of the book: the one that lies there, else one
// joined in the folder work of RootWork.
func (b *build) m4b(ctx context.Context) (from plan.BookFiles, work string, err error) {
	if err := b.sound(ctx); err != nil {
		return from, "", err
	}
	place := b.at(b.book.Files[0].Name)
	if joins(b.book) {
		if work, err = b.join(ctx); err != nil {
			return from, "", err
		}
		place = model.Place{Root: model.RootWork, Rel: path.Join(work, files.JoinedBook)}
	}
	found, err := scan.Read(b.lib.Folders, model.Place{Root: place.Root, Rel: path.Dir(place.Rel)}, []model.File{{Name: path.Base(place.Rel)}})
	if err != nil {
		return from, "", err
	}
	from.Track = found.Tracks[0]
	if from.Track.Problem != "" {
		return from, "", fmt.Errorf("%s: %s", place, from.Track.Problem)
	}
	from.Sum, err = scan.SumAt(b.lib.Folders, place)
	from.Was = plan.ReadBook(from.Track.Tags)
	return from, work, err
}

// sound refuses a book with a damaged file. One that lacks only its last moment
// is none (owner, 02.01.2027); it is noted in frayed. If an end could not be
// listened to, another try may help: errFrayed, unless another file is damaged.
func (b *build) sound(ctx context.Context) error {
	b.frayed = nil
	var unheard error
	for _, part := range b.book.Files[:b.book.Audio] {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		damage, _, err := scan.CheckByEar(ctx, b.lib.Folders, b.at(part.Name), b.s.in.Ears)
		if errors.Is(err, scan.ErrUnheard) && ctx.Err() == nil {
			unheard = fmt.Errorf("%w: %s: %w", errFrayed, part.Name, err)
			continue
		}
		if err != nil {
			return err
		}
		switch damage {
		case model.Whole:
		case model.Frayed:
			b.frayed = append(b.frayed, model.Doubt{Kind: model.DoubtFrayed, Name: part.Name})
		default:
			return fmt.Errorf("%w: %s", errDamaged, part.Name)
		}
	}
	return unheard
}

// joins says whether an m4b must be made of the files of a book.
func joins(book model.WaitingBook) bool {
	return book.Audio != 1 || !IsM4B(book.Files[0].Name)
}

// join makes the m4b, unless one of the same parts is there. The list names
// its folder first, so a crash leaves nothing nobody knows of.
func (b build) join(ctx context.Context) (work string, err error) {
	if b.s.in.Joiner == nil {
		return "", errNoJoiner
	}
	parts, chapters := b.parts()
	work = b.key(parts, chapters)
	if err := b.s.in.Waiting.SetPlan(b.book.Folder, work, 0); err != nil {
		return "", err
	}
	place := model.Place{Root: model.RootWork, Rel: path.Join(work, files.JoinedBook)}
	there, err := scan.Exists(b.lib.Folders, place)
	if err != nil || there {
		return work, err
	}
	if err := b.lib.Folders.NewWork(work); err != nil {
		return "", err
	}
	to, err := b.lib.Folders.Abs(place)
	if err != nil {
		return "", err
	}

	for i := range parts {
		if parts[i].File, err = b.lib.Folders.Abs(b.at(parts[i].File)); err != nil {
			return "", err
		}
	}
	defer b.s.in.forget(b.book.Folder)
	err = b.s.in.Joiner.Join(ctx, parts, chapters, to, func(done time.Duration) {
		b.s.in.joining(b.book.Folder, done, b.book.Length)
	})
	if errors.Is(err, ffmpeg.ErrDecode) && len(b.frayed) > 0 {
		err = fmt.Errorf("%w: %w", errFrayed, err) // damage, or it was away for a moment
	}
	return work, err
}

// parts are the files by their names in the folder, each a chapter; or the
// chapters, if a file has some of its own or the owner took Audible's.
func (b build) parts() ([]ffmpeg.Part, []model.Chapter) {
	one := len(b.book.Chapters) == b.book.Audio
	parts := make([]ffmpeg.Part, b.book.Audio)
	for i, file := range b.book.Files[:b.book.Audio] {
		frayed := slices.ContainsFunc(b.frayed, func(d model.Doubt) bool { return d.Name == file.Name })
		parts[i] = ffmpeg.Part{File: file.Name, Name: filepath.Base(file.Name), Frayed: frayed}
		if one {
			parts[i].Name = model.OneLine(b.book.Chapters[i].Title)
		}
	}
	if b.book.Chosen != nil {
		return parts, b.book.Chosen.Chapters
	}
	if one {
		return parts, nil // the driver knows better where each begins
	}

	var chapters []model.Chapter
	last := time.Duration(-1)
	for _, chapter := range b.book.Chapters {
		start := chapter.Start.Truncate(time.Millisecond)
		if len(chapters) == 0 && start > 0 {
			chapters, last = []model.Chapter{{Title: model.OneLine(b.book.Title)}}, 0
		}
		if start > last {
			chapters, last = append(chapters, model.Chapter{Start: start, Title: model.OneLine(chapter.Title)}), start
		}
	}
	return parts, chapters
}

// key names what is joined by all it is made of: other files, another order
// or other chapters are another m4b.
func (b build) key(parts []ffmpeg.Part, chapters []model.Chapter) string {
	hash := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(hash, "%q %q\n", b.sumOf(part.File), part.Name)
	}
	for _, chapter := range chapters {
		fmt.Fprintf(hash, "%d %q\n", chapter.Start.Milliseconds(), chapter.Title)
	}
	return hex.EncodeToString(hash.Sum(nil)[:16])
}

// cover has the picture come along: a file beside the sound, or what was in a
// file that is joined, as the m4b has it no more. One of Audible takes its
// place; the own goes to the trash with the folder.
func (b build) cover(from *plan.BookFiles) error {
	if sum := b.book.Wanted().Cover; sum != "" {
		picture, _, err := b.s.in.Waiting.Cover(b.book.Folder, sum)
		if err == nil && !b.written(from, picture) {
			err = errPicture
		}
		return err
	}
	name := b.book.CoverFrom
	if name == "" {
		return nil
	}
	if !scan.Music(name) {
		side := plan.Side{From: b.at(name), Sum: b.sumOf(name), Path: path.Join(path.Dir(from.Path), model.CoverStem+strings.ToLower(path.Ext(name)))}
		from.Sides = append(from.Sides, side)
		return nil
	}
	if !joins(b.book) {
		return nil
	}

	pictures, err := scan.Pictures(b.lib.Folders, b.at(name))
	if err != nil {
		return err
	}
	b.written(from, scan.Front(pictures)) // one that is none stays behind
	return nil
}

// written makes a picture the cover file, if it can be one.
func (b build) written(from *plan.BookFiles, picture []byte) bool {
	ext := scan.PictureExt(picture)
	if ext == "" {
		return false
	}
	from.Written = append(from.Written, plan.Written{Path: path.Join(path.Dir(from.Path), model.CoverStem+ext), Content: string(picture)})
	return true
}
