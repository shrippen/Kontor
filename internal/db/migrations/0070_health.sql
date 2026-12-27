-- The page on the health of the collection and of Kontor (#266).

-- Catalogue: the folders Kontor works in as last measured.
CREATE TABLE health_places (
    name   TEXT PRIMARY KEY,
    state  TEXT NOT NULL,
    disk   INTEGER NOT NULL, -- the device; 0 unless state is "ok"
    free   INTEGER NOT NULL, -- bytes
    memory INTEGER NOT NULL  -- 1: the disk lies in memory
) WITHOUT ROWID;

-- Record: one value per day and name, such as the free bytes of a folder; a year.
CREATE TABLE health_days (
    name  TEXT NOT NULL,
    day   TEXT NOT NULL,
    value INTEGER NOT NULL,
    PRIMARY KEY (name, day)
) WITHOUT ROWID;

-- Catalogue: single numbers of the last measuring, such as the time of the
-- newest backup.
CREATE TABLE health_notes (
    name  TEXT PRIMARY KEY,
    value INTEGER NOT NULL
) WITHOUT ROWID;

-- Catalogue: how the last scan of each library ended; library "" is the music.
CREATE TABLE health_scans (
    library TEXT PRIMARY KEY,
    ended   INTEGER NOT NULL,
    problem TEXT NOT NULL, -- "": it ended well
    items   INTEGER NOT NULL,
    read    INTEGER NOT NULL,
    gone    INTEGER NOT NULL
) WITHOUT ROWID;

-- Record: the last answer and the last failure of each outside service. No
-- address and nothing asked for is kept.
CREATE TABLE health_outside (
    name    TEXT PRIMARY KEY,
    ok      INTEGER NOT NULL DEFAULT 0,
    failed  INTEGER NOT NULL DEFAULT 0,
    problem TEXT NOT NULL DEFAULT '',
    status  INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
