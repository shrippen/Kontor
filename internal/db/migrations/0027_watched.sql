-- Record: the artists the owner watches, with the profile (B-01, B-02).
CREATE TABLE watched (
    artist_id TEXT PRIMARY KEY, -- of MusicBrainz
    name      TEXT NOT NULL,
    since     TEXT NOT NULL,    -- releases from this day on are told
    kinds     TEXT NOT NULL,    -- JSON, e.g. ["Album","Live"]
    added     INTEGER NOT NULL  -- s since 1970
) WITHOUT ROWID;

-- Record: what became of a new release (B-03).
CREATE TABLE news_seen (
    group_id TEXT PRIMARY KEY,
    state    TEXT NOT NULL,    -- "told" or "hidden"
    at       INTEGER NOT NULL  -- s since 1970
) WITHOUT ROWID;

-- Record: the sure releases of albums that waited in the inbox, so each is
-- told once (W-03).
CREATE TABLE hits (
    folder     TEXT NOT NULL,
    release_id TEXT NOT NULL,
    artist     TEXT NOT NULL,
    title      TEXT NOT NULL,
    told       INTEGER NOT NULL DEFAULT 0, -- s since 1970, 0 while not sent
    PRIMARY KEY (folder, release_id)
) WITHOUT ROWID;
