-- Catalogue: what ListenBrainz, Deezer and Last.fm name as similar to artists
-- of the library (#285), asked again after weeks (A-14). rank 0 is closest.
CREATE TABLE discover_similar (
    source    TEXT NOT NULL,
    seed      TEXT NOT NULL, -- artist ID
    rank      INTEGER NOT NULL,
    artist_id TEXT NOT NULL, -- "" where the source has none
    name      TEXT NOT NULL,
    PRIMARY KEY (source, seed, rank)
) WITHOUT ROWID;

-- Catalogue: when a source was last asked for an artist, and whether it
-- answered; "musicbrainz" stands for the discography.
CREATE TABLE discover_tried (
    source TEXT NOT NULL,
    seed   TEXT NOT NULL,
    tried  INTEGER NOT NULL, -- s since 1970
    ok     INTEGER NOT NULL,
    PRIMARY KEY (source, seed)
) WITHOUT ROWID;

-- Catalogue: the similar artists as last worked out, the best first.
CREATE TABLE discover_found (
    pos       INTEGER PRIMARY KEY,
    artist_id TEXT NOT NULL,
    name      TEXT NOT NULL,
    because   TEXT NOT NULL -- JSON, names of artists of the library
);

-- Catalogue: how often Navidrome's user heard each artist, by the key of the name.
CREATE TABLE discover_plays (
    name  TEXT PRIMARY KEY,
    plays INTEGER NOT NULL
) WITHOUT ROWID;

-- Catalogue: why a source could not be asked last time, "" for not at all.
CREATE TABLE discover_sources (
    source  TEXT PRIMARY KEY,
    trouble TEXT NOT NULL
) WITHOUT ROWID;

-- Record: suggestions the owner put aside.
CREATE TABLE discover_hidden (
    kind TEXT NOT NULL, -- artist or album
    id   TEXT NOT NULL, -- artist or release group, "" for an artist by name only
    name TEXT NOT NULL,
    PRIMARY KEY (kind, id, name)
) WITHOUT ROWID;
