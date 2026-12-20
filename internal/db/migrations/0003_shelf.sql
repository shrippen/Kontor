-- Catalogue: a small copy of each album's cover and the colour most of it
-- has, for the shelf and the cover wall; empty for an album without one.
-- No row: not read yet, so the next scan reads every album again and fills
-- the new columns below.
CREATE TABLE covers (
    folder TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE,
    color  TEXT NOT NULL,
    thumb  BLOB NOT NULL
);

-- What lists show of an album's tracks, so they need not read them all.
ALTER TABLE albums ADD COLUMN synced INTEGER NOT NULL DEFAULT 0;
ALTER TABLE albums ADD COLUMN instrumental INTEGER NOT NULL DEFAULT 0;
ALTER TABLE albums ADD COLUMN bit_depth INTEGER NOT NULL DEFAULT 0;
