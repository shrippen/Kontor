package bookcare

import (
	"context"
	"errors"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// One book on the shelf gets other fields or another cover. Both jobs run in
// the queue of what is put right, and outlive a restart:
//
//	form ─AskEdit─► job: disk as shown? ─► plan.EditBook ─► stored preview
//	preview ─AskWrite─► job: Apply ─► the library is read again, see cmd/kontor

const (
	askEdit  jobs.Kind = "edit"       // makes the preview
	askWrite jobs.Kind = "edit.write" // carries it out
)

// CoverSource says where the new cover of a book is from.
type CoverSource string

const (
	CoverKept     CoverSource = "" // the book keeps what it has
	CoverUploaded CoverSource = "upload"
	CoverShop     CoverSource = "audible" // what Audible has for the ASIN
)

// ErrPicture means the new cover is no picture that can be used.
var ErrPicture = model.BadInput("this is no JPEG, PNG or WebP picture of at most 20 MB and 64 megapixels")

// ErrNoPicture means "own file" was chosen and there is none.
var ErrNoPicture = model.BadInput("choose a picture first")

// ErrSeveral means series or part were to change of a book whose files speak of
// several.
var ErrSeveral = plan.ErrSeriesUnclear

// ErrPartList means a part would read as several.
var ErrPartList = model.BadInput("a part of a series cannot hold a semicolon")

// SeriesLock says why series and part cannot be changed.
type SeriesLock string

const (
	SeriesOpen    SeriesLock = ""
	SeriesUnread  SeriesLock = "unread"  // the book is not read yet as it must be
	SeriesUnclear SeriesLock = "unclear" // the files do not all name the same one
)

// Wanted is what the owner asks a book to be.
type Wanted struct {
	Seen    string      `json:"seen"` // what the page showed, see Editing.Seen
	Fields  books.Edits `json:"fields"`
	Cover   CoverSource `json:"cover,omitempty"`
	Picture []byte      `json:"picture,omitempty"` // of CoverUploaded
	// One means the owner said that files naming different books are one.
	One bool `json:"one,omitempty"`
	// Adopt are fields guessed from the folder that are to go into the tags.
	Adopt []books.BookField `json:"adopt,omitempty"`
}

// Editing is what the page of a book to change shows.
type Editing struct {
	Book    model.BookEntry // as the catalogue has it
	Fields  map[books.BookField]string
	Cover   CoverSource // as asked for last
	Seen    string
	Why     FixWhy // why nothing of the book may change, or ""
	Can     bool   // changes are made at all
	Busy    bool   // a preview or the writing waits or runs
	Failed  error  // why the last of them failed
	Planned *model.Change
	Written int64            // the change that wrote the book, while it stands
	Own     bool             // the cover of the preview was uploaded, and stays without a new file
	Names   []model.BookSaid // what the files name, if that may be several books
	One     bool             // the owner said they are one
	Adopt   []books.BookField
	Locked  SeriesLock
	Reading bool // the catalogue does not know yet what was written
}

// bookKey names one book in the queue.
type bookKey struct {
	Library string `json:"library"`
	Folder  string `json:"folder"`
}

func (k bookKey) String() string { return path.Join(k.Library, k.Folder) }

type keptEdit struct {
	bookKey
	Wanted
}

type keptWrite struct {
	bookKey
	ID int64 `json:"id"`
}

// asked is what Care keeps in memory of the last request for a book.
type asked struct {
	wanted  Wanted
	written int64
	writing bool  // the writing was asked for last, so its failure counts
	own     int64 // the preview whose cover was uploaded
}

// Editing tells what there is to show of a book that is to change.
func (s *Care) Editing(library, folder string) (Editing, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return Editing{}, err
	}
	book, err := lib.current(folder)
	if err != nil {
		return Editing{}, err
	}
	out := Editing{Book: book, Fields: books.Texts(book.Book), Seen: seenOf(book), Can: s.serving()}
	if out.Why, err = lib.unfit(book); err != nil {
		return out, err
	}

	out.Locked = lockOf(book)
	if mixed(book.Said) {
		out.Names = book.Said
	}

	last := out.fill(lib)
	if err := s.written(lib, &out); err != nil {
		return out, err
	}

	fixes, _ := s.books.Queues()
	if fixes == nil {
		return out, nil
	}
	key := bookKey{library, folder}.String()
	if out.Busy = fixes.Busy(askEdit, key) || fixes.Busy(askWrite, key); out.Busy {
		return out, nil
	}
	if last.writing {
		if out.Failed = fixes.Err(askWrite, key); out.Failed != nil {
			return out, nil
		}
	}
	if out.Failed = fixes.Err(askEdit, key); out.Failed != nil {
		return out, nil
	}
	out.Planned, err = lib.planned(folder)
	out.Own = out.Planned != nil && out.Planned.ID == last.own
	return out, err
}

// fill puts into the fields what was asked for last, and says what that was.
func (e *Editing) fill(lib *tended) (last asked) {
	found, ok := lib.edits.Load(e.Book.Folder)
	if !ok {
		return last
	}
	last = found.(asked)
	e.Written = last.written
	// What was typed for another state of the book would undo what changed.
	if last.wanted.Seen != e.Seen {
		return last
	}
	e.Cover, e.One, e.Adopt = last.wanted.Cover, last.wanted.One, last.wanted.Adopt
	maps.Copy(e.Fields, last.wanted.Fields)

	// What was refused does not stand in a field that cannot be typed in.
	if e.Locked != SeriesOpen {
		texts := books.Texts(e.Book.Book)
		e.Fields[books.FieldSeries], e.Fields[books.FieldPart] = texts[books.FieldSeries], texts[books.FieldPart]
	}
	return last
}

// lockOf is the SeriesLock of a book; in doubt it is locked.
func lockOf(book model.BookEntry) SeriesLock {
	switch {
	case book.Said == nil:
		return SeriesUnread
	case book.SeriesUnclear:
		return SeriesUnclear
	}
	return SeriesOpen
}

// written drops the note of a change that was taken back since, and says
// whether the catalogue has yet to learn of one that stands.
func (s *Care) written(lib *tended, out *Editing) error {
	if out.Written == 0 {
		return nil
	}
	made, err := lib.Changes.Get(out.Written)
	if err != nil {
		return err
	}
	if made.State != model.StateApplied {
		out.Written = 0
		return nil
	}
	out.Reading, err = s.books.Unread(lib.Name)
	return err
}

// planned is the newest preview of the book, or nil. One of pictures alone is
// of another kind.
func (l *tended) planned(folder string) (*model.Change, error) {
	edit, err := l.Changes.PlannedEdit(folder)
	if err != nil {
		return nil, err
	}
	pictures, err := l.Changes.PlannedPictures(folder)
	if err != nil {
		return nil, err
	}
	if pictures.ID > edit.ID {
		edit = pictures
	}
	if edit.ID == 0 {
		return nil, nil
	}
	return &edit, nil
}

// current is a book of the catalogue with its files in the order of a book.
func (l *tended) current(folder string) (model.BookEntry, error) {
	book, err := l.Books.Get(folder)
	if err != nil {
		return book, err
	}
	files := make([]model.File, len(book.Files))
	for i, file := range book.Files {
		files[i] = file.File
	}
	book.Files = asBook(files)
	return book, nil
}

// seenOf stands for what a page shows of a book: its files and fields.
func seenOf(book model.BookEntry) string {
	texts := books.Texts(book.Book)
	var fields []string
	for _, name := range []books.BookField{books.FieldTitle, books.FieldSubtitle, books.FieldPublisher, books.FieldAuthors, books.FieldNarrators, books.FieldSeries,
		books.FieldPart, books.FieldYear, books.FieldASIN, books.FieldLanguage, books.FieldAbout} {
		fields = append(fields, texts[name])
	}
	return books.Shown(books.FilesOf(model.WaitingBook{BookEntry: book}), fields...)
}

// unfit says why nothing of a book may change, or "".
func (l *tended) unfit(book model.BookEntry) (FixWhy, error) {
	shut, err := l.Books.Shut()
	if err != nil {
		return "", err
	}
	why := noWrite(book, room{shut: shut.Set().By(book.Folder)}, l.partial())
	switch {
	case why != "":
		return why, nil
	case books.BadName(book):
		return fixName, nil
	case book.Broken > 0:
		return fixUnread, nil
	}
	return "", nil
}

// free is what there is to edit of a book, or why it may not be asked now.
func (s *Care) free(library, folder string) (Editing, error) {
	now, err := s.Editing(library, folder)
	switch {
	case err != nil:
		return now, err
	case !now.Can:
		return now, books.ErrReadOnly
	case now.Busy:
		return now, books.ErrNotNow
	case now.Why != "":
		return now, FixSkip{Folder: folder, Why: now.Why}
	}
	return now, nil
}

// AskEdit queues the preview of a change of a book. It is refused if the book
// is not what the page showed any more.
func (s *Care) AskEdit(library, folder string, want Wanted) error {
	defer s.books.HoldTurn()()
	now, err := s.free(library, folder)
	if err != nil {
		return err
	}
	// Kept for the page, without the picture: it can be large.
	typed := want
	typed.Picture = nil
	s.tended[library].typed(folder, typed)
	if want.Seen != now.Seen {
		return books.ErrChanged
	}
	was, then := states(now.Book, want)
	if err := books.Complete(then); err != nil {
		return err
	}
	// Tags of files that name different books are levelled only on the owner's word.
	if !want.One && mixed(now.Book.Said) && !reflect.DeepEqual(was, then) {
		return books.ErrMixed
	}
	if err := seriesFits(now.Locked, was, then); err != nil {
		return err
	}

	// A browser sends no file twice: that of the preview shown stays.
	if want.Cover == CoverUploaded && len(want.Picture) == 0 {
		if !now.Own {
			return ErrNoPicture
		}
		if want.Picture, err = s.PreviewCover(library, now.Planned.ID); err != nil {
			return err
		}
	}

	key := bookKey{library, folder}
	fixes, _ := s.books.Queues()
	return jobs.AddData(fixes, askEdit, key.String(), keptEdit{key, want}, s.editWork)
}

// seriesFits refuses a change of series or part that cannot be written.
func seriesFits(lock SeriesLock, was, now model.Book) error {
	switch {
	case slices.Equal(was.Series, now.Series):
		return nil
	case lock != SeriesOpen:
		return ErrSeveral
	case len(now.Series) > 0 && strings.Contains(now.Series[0].Part, ";"):
		return ErrPartList
	}
	return nil
}

// AskWrite queues carrying out the preview the owner saw.
func (s *Care) AskWrite(library, folder string, id int64) error {
	defer s.books.HoldTurn()()
	now, err := s.free(library, folder)
	if err != nil {
		return err
	}
	if now.Planned == nil || now.Planned.ID != id {
		return books.ErrNoPlan
	}
	s.tended[library].writingAsked(folder)
	key := bookKey{library, folder}
	fixes, _ := s.books.Queues()
	return jobs.AddData(fixes, askWrite, key.String(), keptWrite{key, id}, s.writeWork)
}

// typed notes what the owner asked for, for the page to show.
func (l *tended) typed(folder string, want Wanted) {
	found, _ := l.edits.Load(folder)
	last, _ := found.(asked)
	l.edits.Store(folder, asked{wanted: want, own: last.own})
}

// uploaded notes that the cover of this preview is the owner's file.
func (l *tended) uploaded(folder string, id int64) {
	found, _ := l.edits.Load(folder)
	last, _ := found.(asked)
	last.own = id
	l.edits.Store(folder, last)
}

// writingAsked has the page tell why the writing fails, beside the fields.
func (l *tended) writingAsked(folder string) {
	found, _ := l.edits.Load(folder)
	last, _ := found.(asked)
	last.writing = true
	l.edits.Store(folder, last)
}

// editWork is the job behind AskEdit.
func (s *Care) editWork(_ string, kept keptEdit) func(context.Context) error {
	return func(ctx context.Context) error {
		lib, err := s.shelf(kept.Library)
		if err != nil {
			return err
		}
		// After a restart the catalogue is as old as the program: read first.
		if err := s.awaitScan(ctx, lib); err != nil {
			return err
		}
		return lib.preview(ctx, s.books, kept)
	}
}

// writeWork is the job behind AskWrite. The preview holds all it needs; after
// a restart it may be done already.
func (s *Care) writeWork(_ string, kept keptWrite) func(context.Context) error {
	return func(context.Context) error {
		lib, err := s.shelf(kept.Library)
		if err != nil {
			return err
		}
		lib.writingAsked(kept.Folder) // a job that came back has nothing noted
		made, err := lib.Changes.Get(kept.ID)
		if err != nil {
			return err
		}
		if made.State != model.StateApplied {
			if err := lib.Changes.Apply(kept.ID); err != nil {
				return err
			}
		}
		lib.edits.Store(kept.Folder, asked{written: kept.ID})
		return nil
	}
}

// preview plans the change and stores it, if catalogue and disk are still as
// the page showed them.
func (l *tended) preview(ctx context.Context, shelves *books.Service, kept keptEdit) error {
	book, err := l.current(kept.Folder)
	if err != nil {
		return err
	}
	if seenOf(book) != kept.Seen {
		return books.ErrChanged
	}
	if err := l.Changes.Writable(); err != nil {
		return err
	}

	// Asked first: it takes the network, and what is read below must be fresh.
	picture := kept.Picture
	if kept.Cover == CoverShop {
		if picture, err = shelves.ShopCover(ctx, l.Name, kept.Fields.On(book.Book).ASIN); err != nil {
			return err
		}
	}

	editing, err := l.editing(ctx, book, kept.Wanted)
	if err != nil {
		return err
	}
	if kept.Cover != CoverKept {
		ext := scan.PictureExt(picture)
		if ext == "" {
			return ErrPicture
		}
		place := model.Place{Root: model.RootLibrary, Rel: path.Join(book.Folder, model.CoverStem+ext)}
		editing.Cover = &plan.Picture{Place: place, Content: string(picture)}
	}
	planned, err := plan.EditBook(editing, time.Now())
	if err != nil {
		return err
	}
	stored, err := l.Changes.Preview(planned, model.OriginOwner)
	if err == nil && kept.Cover == CoverUploaded {
		l.uploaded(kept.Folder, stored.ID)
	}
	return err
}

// states are what a book said on the page, and what it is to say. What was
// guessed from the folder and stays is not written, unless the owner asks.
func states(book model.BookEntry, want Wanted) (was, now model.Book) {
	was, now = book.Book.Clean(), want.Fields.On(book.Book)
	was.Description, now.Description = scan.Shown(was.Description), scan.Shown(now.Description)
	if slices.Contains(want.Adopt, books.FieldTitle) && book.TitleFrom == model.FromFolder {
		was.Title = ""
	}
	if slices.Contains(want.Adopt, books.FieldAuthors) && book.AuthorFrom == model.FromFolder {
		was.Authors = nil
	}
	return was, now
}

// editing is what plan.EditBook needs of a book, read from its files.
func (l *tended) editing(ctx context.Context, book model.BookEntry, want Wanted) (plan.BookEditing, error) {
	was, now := states(book, want)
	out := plan.BookEditing{Folder: book.Folder, Was: was, Now: now}
	if err := books.Complete(now); err != nil {
		return out, err
	}

	sums, err := l.own(ctx, book)
	if err != nil {
		return out, err
	}
	found, err := l.readNow(book)
	if err != nil {
		return out, err
	}
	var said []model.BookSaid
	for _, track := range found.Tracks {
		if !track.Readable() {
			return out, books.ErrChanged
		}
		said = append(said, books.SaidBy(track))
		out.Tracks = append(out.Tracks, plan.Wish{Track: track, Sum: sums[found.Below(track)]})
	}

	if !want.One && mixed(said) && !reflect.DeepEqual(was, now) {
		return out, FixSkip{Folder: book.Folder, Why: fixMixed}
	}

	for _, file := range book.Files {
		if strings.Contains(file.Name, "/") {
			continue // of a disc: nothing is read from there before the folder's own
		}
		name := strings.ToLower(file.Name)
		kept := plan.Kept{Place: model.Place{Root: model.RootLibrary, Rel: path.Join(book.Folder, file.Name)}, Sum: sums[file.Name]}
		switch {
		case name == model.BookDesc || name == model.BookReader:
			out.Texts = append(out.Texts, kept)
		case model.IsCover(name):
			out.Covers = append(out.Covers, kept)
		}
	}
	return out, nil
}

// own are the hashes of the files of a book, none other than the catalogue has.
// Books may lie below its folder: what is theirs is left alone.
//
//	Fog/a.m4b, Fog/Sea/b.m4b ─► of Fog: a.m4b
func (l *tended) own(ctx context.Context, book model.BookEntry) (map[string]string, error) {
	folder := model.Place{Root: model.RootLibrary, Rel: book.Folder}
	list, _, err := scan.Tree(ctx, l.Folders, folder)
	if err != nil {
		return nil, err
	}
	all, err := l.Books.Cards()
	if err != nil {
		return nil, err
	}
	theirs := func(name string) bool {
		rel := path.Join(book.Folder, name)
		return slices.ContainsFunc(all, func(other model.BookEntry) bool {
			return other.Folder != book.Folder && strings.HasPrefix(rel, other.Folder+"/")
		})
	}
	known, names := map[string]bool{}, []string{}
	for _, file := range book.Files {
		known[file.Name], names = true, append(names, file.Name)
	}
	var same []model.File
	for _, file := range list {
		if known[file.Name] || scan.Music(file.Name) && !model.AppleDouble(file.Name) && !theirs(file.Name) {
			same = append(same, file)
		}
	}
	if !scan.Same(books.FilesOf(model.WaitingBook{BookEntry: book}), same) {
		return nil, books.ErrChanged
	}

	held, err := change.Sums(ctx, l.Folders, folder, names)
	if err != nil {
		return nil, err
	}
	sums := map[string]string{}
	for _, file := range held {
		sums[file.Name] = file.Sum
	}
	return sums, nil
}

// PreviewCover is the new cover of a preview, nil if it has none.
func (s *Care) PreviewCover(library string, id int64) ([]byte, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	return lib.Changes.Cover(id)
}

// Unchanged says whether a request failed for changing nothing.
func Unchanged(err error) bool { return errors.Is(err, plan.ErrSame) }

// Mixed says whether a request failed for files that name several books.
func Mixed(err error) bool {
	skip, ok := errors.AsType[FixSkip](err)
	return ok && skip.Why == fixMixed
}
