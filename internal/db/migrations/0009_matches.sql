-- Catalogue: what the last search found for each inbox folder in auto and
-- preview (E-06, E-07): up to five releases, best first, or why there are
-- none. changed is the newest file's time (Unix ns) when it was searched;
-- a folder written to since is searched again. Gone folders are dropped.
CREATE TABLE matches (
    folder     TEXT PRIMARY KEY,
    changed    INTEGER NOT NULL,
    searched   INTEGER NOT NULL,
    candidates TEXT NOT NULL,
    problem    TEXT NOT NULL
) WITHOUT ROWID;
