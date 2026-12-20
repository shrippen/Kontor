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
    size      INTEGER NOT NULL,
    before    TEXT NOT NULL,
    after     TEXT NOT NULL,
    done      INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (change_id, seq)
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
