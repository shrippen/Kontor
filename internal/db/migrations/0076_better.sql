-- Record: why a previewed or applied replacement is not proven to be better
-- and whole, as a JSON list (Z-12); '' for none.
ALTER TABLE changes ADD COLUMN doubts TEXT NOT NULL DEFAULT '';

-- Record: albums the owner keeps as they are, though they are lossy or look so.
CREATE TABLE lossy_hidden (
    folder TEXT PRIMARY KEY
) WITHOUT ROWID;

-- Catalogue: the codecs of every album are read from the index alone (the list
-- of the lossy ones; 7,000 albums: 390 ms to 100 ms under load).
CREATE INDEX tracks_codec ON tracks(folder, codec, bitrate) WHERE codec != '';
