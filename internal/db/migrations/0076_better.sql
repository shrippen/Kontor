-- Record: why a previewed or applied replacement is not proven to be better
-- and whole, as a JSON list (Z-11); '' for none.
ALTER TABLE changes ADD COLUMN doubts TEXT NOT NULL DEFAULT '';

-- Record: albums the owner keeps as they are, though they are lossy or look so.
CREATE TABLE lossy_hidden (
    folder TEXT PRIMARY KEY
) WITHOUT ROWID;
