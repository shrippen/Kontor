-- Catalogue: pictures found or uploaded to choose a cover or the picture of an
-- artist from (C-01, C-02). They can be searched again; they go once one is
-- written, or after a week. owner: "album:<folder>" or "artist:<id>".
-- Of a picture that lies on the disk only the small copy and its place are
-- kept; a picture from elsewhere is kept whole, 60 MB of them per owner.
CREATE TABLE picture_offers (
    owner   TEXT NOT NULL,
    sum     TEXT NOT NULL, -- of the picture
    medium  INTEGER NOT NULL, -- the picture of a disc
    source  TEXT NOT NULL,
    note    TEXT NOT NULL,
    address TEXT NOT NULL,
    disc    INTEGER NOT NULL,
    width   INTEGER NOT NULL,
    height  INTEGER NOT NULL,
    size    INTEGER NOT NULL, -- bytes of the whole picture
    place   TEXT NOT NULL, -- "library:<file or track>", "" if kept here
    added   INTEGER NOT NULL, -- ns since 1970
    picture BLOB, -- NULL where place names it
    thumb   BLOB NOT NULL,
    PRIMARY KEY (owner, sum, medium)
);

-- Catalogue: the last search for each owner, and the services that failed.
CREATE TABLE picture_looks (
    owner  TEXT PRIMARY KEY,
    looked INTEGER NOT NULL, -- ns since 1970
    missed TEXT NOT NULL,    -- e.g. "caa,deezer"
    left_out INTEGER NOT NULL -- pictures over the limit
) WITHOUT ROWID;
