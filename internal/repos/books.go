package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// ErrNoBook means the library has no book in that folder.
var ErrNoBook = model.NotFound("no such book")

// Books is the catalogue of one library of audiobooks: what its last scan
// found.
type Books struct {
	db      *sql.DB
	library string
}

// NewBooks returns the store on d for a library, by its name in kontor.yaml.
func NewBooks(d *sql.DB, library string) *Books { return &Books{db: d, library: library} }

const bookCols = `folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio,
	broken, color, chapters_read, again, desc_other, author_from, title_from, said, series_unclear, subtitle, publisher`

// Cards returns every book as lists show it.
func (r *Books) Cards() ([]model.BookEntry, error) {
	return collect(r.db, "SELECT "+bookCols+" FROM books WHERE library = ?",
		[]any{r.library}, func(row scanner) (model.BookEntry, error) { return scanBook(row) })
}

// Unread returns the folders of the books not all of which could be read.
func (r *Books) Unread() ([]string, error) {
	return NewAlbums(r.db).folders("SELECT folder FROM books WHERE library = ? AND again ORDER BY folder", r.library)
}

// Faces returns how lists show the books in these folders, by folder.
func (r *Books) Faces(folders []string) (map[string]model.Face, error) {
	return faces(r.db, "SELECT folder, title, replace(authors, '; ', ', '), color FROM books WHERE folder IN ("+namesAsked+") AND library = ?", folders, r.library)
}

// Get returns a book with its description, chapters and files.
func (r *Books) Get(folder string) (model.BookEntry, error) {
	var id int64
	var description string
	row := r.db.QueryRow("SELECT "+bookCols+", id, description FROM books WHERE library = ? AND folder = ?", r.library, folder)
	book, err := scanBook(row, &id, &description)
	if errors.Is(err, sql.ErrNoRows) {
		return book, ErrNoBook
	}
	if err != nil {
		return book, err
	}

	book.Description = description
	if book.Chapters, err = r.chapters(id); err != nil {
		return book, err
	}
	book.Files, err = r.filesOf(id)
	return book, err
}

func (r *Books) chapters(id int64) ([]model.Chapter, error) {
	return collect(r.db, "SELECT start_ms, title FROM book_chapters WHERE book_id = ? ORDER BY number",
		[]any{id}, func(row scanner) (model.Chapter, error) {
			var chapter model.Chapter
			var start int64
			if err := row.Scan(&start, &chapter.Title); err != nil {
				return chapter, err
			}
			chapter.Start = time.Duration(start) * time.Millisecond
			return chapter, nil
		})
}

func (r *Books) filesOf(id int64) ([]model.BookFile, error) {
	return collect(r.db, "SELECT name, size, changed, problem FROM book_files WHERE book_id = ? ORDER BY name",
		[]any{id}, func(row scanner) (model.BookFile, error) {
			var file model.BookFile
			var changed int64
			if err := row.Scan(&file.Name, &file.Size, &changed, &file.Problem); err != nil {
				return file, err
			}
			file.Changed = time.Unix(0, changed)
			return file, nil
		})
}

// ChapterStarts returns where the chapters of each book begin, by folder.
func (r *Books) ChapterStarts() (map[string][]time.Duration, error) {
	return grouped(r.db, `SELECT b.folder, c.start_ms FROM books b JOIN book_chapters c ON c.book_id = b.id
		WHERE b.library = ? ORDER BY b.id, c.number`, []any{r.library}, func(row scanner) (string, time.Duration, error) {
		var folder string
		var start int64
		err := row.Scan(&folder, &start)
		at := time.Duration(start) * time.Millisecond
		return folder, at, err
	})
}

// Thumb returns the small cover of a book; empty if there is none.
func (r *Books) Thumb(folder string) ([]byte, error) {
	var thumb []byte
	err := r.db.QueryRow("SELECT thumb FROM book_covers WHERE book_id = (SELECT id FROM books WHERE library = ? AND folder = ?)",
		r.library, folder).Scan(&thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return thumb, err
}

// Files returns what the last scan saw, per book.
func (r *Books) Files() (map[string][]model.File, error) {
	return grouped(r.db, `SELECT b.folder, f.name, f.size, f.changed FROM books b JOIN book_files f ON f.book_id = b.id
		WHERE b.library = ?`, []any{r.library}, func(row scanner) (string, model.File, error) {
		var folder string
		var file model.File
		var changed int64
		if err := row.Scan(&folder, &file.Name, &file.Size, &changed); err != nil {
			return folder, file, err
		}
		file.Changed = time.Unix(0, changed)
		return folder, file, nil
	})
}

// Descriptions returns those of the books whose desc.txt is not in UTF-8.
func (r *Books) Descriptions() (map[string]string, error) {
	return keyed(r.db, "SELECT folder, description FROM books WHERE library = ? AND desc_other", []any{r.library}, pair[string, string])
}

// Put replaces a book.
func (r *Books) Put(book model.BookEntry) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := r.drop(tx, book.Folder); err != nil {
			return err
		}
		return r.put(newBatch(tx), book)
	})
}

// Move notes that a book lies in another folder now. Did a file get another
// name, the next scan reads it anew. What was noted of that folder is old.
func (r *Books) Move(from, to string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := r.drop(tx, to); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE books SET folder = ? WHERE library = ? AND folder = ?", to, r.library, from)
		return err
	})
}

// Drop removes the books of folders that are gone.
func (r *Books) Drop(folders []string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, folder := range folders {
			if err := r.drop(tx, folder); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Books) drop(tx execer, folder string) error {
	_, err := tx.Exec("DELETE FROM books WHERE library = ? AND folder = ?", r.library, folder)
	return err
}

func (r *Books) put(tx execer, b model.BookEntry) error {
	var series model.BookSeries
	if len(b.Series) > 0 {
		series = b.Series[0]
	}
	var said []byte
	if b.Said != nil {
		said, _ = json.Marshal(b.Said) // plain texts
	}
	res, err := tx.Exec("INSERT INTO books (library, "+bookCols+", description) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		r.library, b.Folder, b.Title, strings.Join(b.Authors, model.PeopleSep), strings.Join(b.Narrators, model.PeopleSep),
		series.Name, series.Part, b.Date, b.ASIN, b.Language, b.Length.Milliseconds(), b.Format, b.Audio, b.Broken, b.Color,
		!b.Unchaptered, b.Again, b.DescOther, b.AuthorFrom, b.TitleFrom, string(said), b.SeriesUnclear, b.Subtitle, b.Publisher, b.Description)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}

	for i, chapter := range b.Chapters {
		if _, err := tx.Exec("INSERT INTO book_chapters (book_id, number, start_ms, title) VALUES (?, ?, ?, ?)",
			id, i+1, chapter.Start.Milliseconds(), chapter.Title); err != nil {
			return err
		}
	}
	for _, file := range b.Files {
		if _, err := tx.Exec("INSERT INTO book_files (book_id, name, size, changed, problem) VALUES (?, ?, ?, ?, ?)",
			id, file.Name, file.Size, file.Changed.UnixNano(), file.Problem); err != nil {
			return err
		}
	}
	if len(b.Thumb) == 0 {
		return nil
	}
	_, err = tx.Exec("INSERT INTO book_covers (book_id, thumb) VALUES (?, ?)", id, b.Thumb)
	return err
}

// scanBook reads bookCols, then more.
func scanBook(row scanner, more ...any) (model.BookEntry, error) {
	var b model.BookEntry
	var authors, narrators, said string
	var series model.BookSeries
	var length int64
	var chaptersRead bool
	err := row.Scan(append([]any{&b.Folder, &b.Title, &authors, &narrators, &series.Name, &series.Part, &b.Date, &b.ASIN,
		&b.Language, &length, &b.Format, &b.Audio, &b.Broken, &b.Color, &chaptersRead, &b.Again, &b.DescOther, &b.AuthorFrom, &b.TitleFrom, &said, &b.SeriesUnclear, &b.Subtitle, &b.Publisher}, more...)...)
	if err == nil && said != "" {
		err = json.Unmarshal([]byte(said), &b.Said)
	}
	b.Authors, b.Narrators = people(authors), people(narrators)
	if series.Name != "" {
		b.Series = []model.BookSeries{series}
	}
	b.Length, b.Unchaptered = time.Duration(length)*time.Millisecond, !chaptersRead
	return b, err
}

// people takes names stored as one text apart.
func people(joined string) []string {
	if joined == "" {
		return nil
	}
	return strings.Split(joined, model.PeopleSep)
}
