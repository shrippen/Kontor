-- Catalogue: the sound of the start of each audio file of the library, taken
-- with fpcalc in the quiet hours (Z-06), and the groups of files that sound
-- the same. A print counts only while the file still has this size and time.
-- The daily copy of the database leaves the prints out: they can be taken again.
CREATE TABLE prints (
    folder    TEXT NOT NULL,
    name      TEXT NOT NULL,
    size      INTEGER NOT NULL,
    changed   INTEGER NOT NULL, -- ns since 1970, as in files
    length_ms INTEGER NOT NULL,
    items     BLOB NOT NULL, -- 32-bit values, little endian; empty: cannot be decoded
    PRIMARY KEY (folder, name)
);
-- They are compared in order of length.
CREATE INDEX prints_length ON prints (length_ms);

CREATE TABLE doubles (
    grp    INTEGER NOT NULL,
    key    TEXT NOT NULL, -- of the sound of its files
    folder TEXT NOT NULL,
    name   TEXT NOT NULL,
    PRIMARY KEY (grp, folder, name)
) WITHOUT ROWID;
