-- Catalogue: what decoding each original of audiobooks and its m4b to their
-- ends found (G-07). Lost, it is found again by decoding them again. No
-- foreign key: a scan replaces the rows of "originals".
CREATE TABLE original_checks (
    name    TEXT PRIMARY KEY, -- of the original
    library TEXT NOT NULL, -- of the book compared with; '': none
    folder  TEXT NOT NULL,
    verdict TEXT NOT NULL, -- '', 'good', 'length', 'unreadable'
    file    TEXT NOT NULL, -- the unreadable one
    checked INTEGER NOT NULL, -- ns since 1970
    sources TEXT NOT NULL, -- every file of the original: name, size, times, measured length; JSON
    m4b     TEXT NOT NULL -- the audio files of the book, the same
) WITHOUT ROWID;
