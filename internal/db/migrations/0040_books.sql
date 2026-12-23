-- Catalogue: the books of the libraries of audiobooks (G-02), each library by
-- its name in kontor.yaml. A folder with audio files is a book; its folders
-- for discs (CD1) belong to it.
CREATE TABLE books (
    id            INTEGER PRIMARY KEY,
    library       TEXT NOT NULL,
    folder        TEXT NOT NULL,
    title         TEXT NOT NULL,
    authors       TEXT NOT NULL, -- "Ann; Bob"
    narrators     TEXT NOT NULL,
    series        TEXT NOT NULL,
    part          TEXT NOT NULL, -- "1", "2.5", "1-3"
    year          TEXT NOT NULL,
    asin          TEXT NOT NULL,
    language      TEXT NOT NULL,
    length_ms     INTEGER NOT NULL,
    format        TEXT NOT NULL, -- "m4b", or "mixed"
    audio         INTEGER NOT NULL, -- audio files
    broken        INTEGER NOT NULL, -- of them, those that cannot be read
    color         TEXT NOT NULL, -- of the cover; '' without one
    chapters_read INTEGER NOT NULL, -- 0: there was no program for it
    again         INTEGER NOT NULL, -- 1: something could not be read, the next scan tries again
    description   TEXT NOT NULL, -- last: lists need not read past it
    UNIQUE (library, folder)
);

CREATE TABLE book_chapters (
    book_id  INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    number   INTEGER NOT NULL,
    start_ms INTEGER NOT NULL,
    title    TEXT NOT NULL,
    PRIMARY KEY (book_id, number)
) WITHOUT ROWID;

-- Every file of a book, to notice changes from outside.
CREATE TABLE book_files (
    book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    name    TEXT NOT NULL, -- "CD1/01.mp3"
    size    INTEGER NOT NULL,
    changed INTEGER NOT NULL, -- ns since 1970
    problem TEXT NOT NULL,
    PRIMARY KEY (book_id, name)
) WITHOUT ROWID;

-- A small copy of the cover; no row for a book without one.
CREATE TABLE book_covers (
    book_id INTEGER PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    thumb   BLOB NOT NULL
);
