-- Record: the only copy. History of all changes and their steps.
CREATE TABLE changes (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    kind     TEXT NOT NULL,
    title    TEXT NOT NULL,
    folder   TEXT NOT NULL,
    state    TEXT NOT NULL,
    note     TEXT NOT NULL DEFAULT '',
    undoes   INTEGER REFERENCES changes(id),
    created  INTEGER NOT NULL
);
CREATE INDEX changes_state ON changes(state);

CREATE TABLE steps (
    change_id INTEGER NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
    seq       INTEGER NOT NULL,
    kind      TEXT NOT NULL,
    from_root TEXT NOT NULL,
    from_rel  TEXT NOT NULL,
    to_root   TEXT NOT NULL,
    to_rel    TEXT NOT NULL,
    from_sum  TEXT NOT NULL,
    to_sum    TEXT NOT NULL DEFAULT '',
    before    TEXT NOT NULL,
    after     TEXT NOT NULL,
    PRIMARY KEY (change_id, seq)
) WITHOUT ROWID;

-- Record: single values, e.g. the mark of the library (services/change).
CREATE TABLE meta (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;

-- Catalogue: rebuilt from the files at any time.
CREATE TABLE albums (
    folder     TEXT PRIMARY KEY,
    artist     TEXT NOT NULL,
    title      TEXT NOT NULL,
    year       INTEGER NOT NULL,
    type       TEXT NOT NULL,
    release_id TEXT NOT NULL,
    tracks     INTEGER NOT NULL
);
CREATE INDEX albums_name ON albums(artist, title);
