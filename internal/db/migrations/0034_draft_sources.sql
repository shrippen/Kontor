-- Record: what other places say of the album of a draft (H-03 to H-05), by
-- the name of the inbox folder and the place, e.g. VGMdb.
CREATE TABLE draft_sources (
    name    TEXT NOT NULL,
    place   TEXT NOT NULL,
    sources TEXT NOT NULL, -- JSON, a list of model.DraftSource
    PRIMARY KEY (name, place)
) WITHOUT ROWID;
