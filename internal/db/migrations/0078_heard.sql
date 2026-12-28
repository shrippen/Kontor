-- Catalogue: what AcoustID heard in each audio file of the library (#290),
-- asked anew after months and once the file has another size or time. title is
-- "" where nothing speaks against the tags; else it names the recording heard,
-- and off how it differs: '' another one, 'live' or 'studio'. failed: the file
-- could not be asked about; it is tried again after days, behind the others.
CREATE TABLE heard (
    folder    TEXT NOT NULL,
    name      TEXT NOT NULL,
    size      INTEGER NOT NULL,
    changed   INTEGER NOT NULL, -- ns since 1970, as in files
    asked     INTEGER NOT NULL, -- s since 1970
    failed    INTEGER NOT NULL,
    recording TEXT NOT NULL,
    artist    TEXT NOT NULL,
    title     TEXT NOT NULL,
    off       TEXT NOT NULL,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
-- The maintenance page reads only these, and a night counts what it has had.
CREATE INDEX heard_other ON heard (folder, name) WHERE title <> '';
CREATE INDEX heard_asked ON heard (asked, folder, failed);

-- Record: albums the owner does not want to be told of, while the same
-- recordings are heard.
CREATE TABLE heard_hidden (
    folder TEXT PRIMARY KEY,
    heard  TEXT NOT NULL -- IDs of the recordings, sorted
) WITHOUT ROWID;
