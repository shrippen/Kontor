-- Record: what taking a book of the inbox in by itself came to (G-06),
-- model.BookAuto or ''. It keeps Audible from being asked twice.
ALTER TABLE waiting_books ADD COLUMN auto TEXT NOT NULL DEFAULT '';
-- Which ASIN each file names was not kept: the next pass reads all once more.
UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'));
-- Record: what the files of a book of a library name, a JSON list of model.BookSaid.
-- '' is not known: the next scan reads the book once more.
ALTER TABLE books ADD COLUMN said TEXT NOT NULL DEFAULT '';
-- When the folder of a waiting book was first not found, in seconds; 0: it is there.
-- Until it is back the book is on no list.
ALTER TABLE waiting_books ADD COLUMN gone INTEGER NOT NULL DEFAULT 0;
-- Record: the audio files of books Kontor takes in by itself no more, wherever they lie
-- now. name is without the folders, asin what the file names or '', why a
-- model.BookHeld, seen in seconds.
CREATE TABLE book_marks (
    name TEXT    NOT NULL,
    size INTEGER NOT NULL,
    asin TEXT    NOT NULL,
    why  TEXT    NOT NULL,
    seen INTEGER NOT NULL,
    PRIMARY KEY (name, size, asin, why)
) WITHOUT ROWID;
