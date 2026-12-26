-- Catalogue: the originals of audiobooks in "backup" (G-07), each folder or
-- loose file directly in it, as the last scan found them.
CREATE TABLE originals (
    name    TEXT PRIMARY KEY,
    loose   INTEGER NOT NULL, -- 1: a file
    problem TEXT NOT NULL -- '', 'shut', 'odd', 'own', 'unread'
) WITHOUT ROWID;

-- Every file of an original, to notice changes from outside.
CREATE TABLE original_files (
    original  TEXT NOT NULL REFERENCES originals(name) ON DELETE CASCADE,
    number    INTEGER NOT NULL, -- audio files first, in the order they are heard
    name      TEXT NOT NULL, -- "CD1/01.mp3"
    size      INTEGER NOT NULL,
    changed   INTEGER NOT NULL, -- ns since 1970
    touched   INTEGER NOT NULL, -- the last write of any kind, ns since 1970
    length_ms INTEGER NOT NULL, -- of an audio file, by its head
    estimated INTEGER NOT NULL, -- 1: length_ms may be a guess
    said      TEXT NOT NULL, -- what its tags name, JSON
    problem   TEXT NOT NULL,
    PRIMARY KEY (original, number)
) WITHOUT ROWID;
