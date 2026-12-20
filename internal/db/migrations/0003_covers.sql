-- Catalogue: a small copy of each album's cover and the colour most of it
-- has, for the shelf and the cover wall. No row: not read yet.
CREATE TABLE covers (
    folder TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE,
    color  TEXT NOT NULL,
    thumb  BLOB NOT NULL
);
