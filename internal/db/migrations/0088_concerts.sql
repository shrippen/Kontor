-- Catalogue: announced concerts of artists (#378), per source and artist, asked
-- again after a week. Those of Ticketmaster go after two weeks without that, as
-- it allows keeping them for a reasonable time only.
CREATE TABLE concerts (
    source   TEXT NOT NULL,
    artist   TEXT NOT NULL, -- ID of MusicBrainz
    id       TEXT NOT NULL, -- at the source
    title    TEXT NOT NULL,
    date     TEXT NOT NULL, -- 2026-12-31
    time     TEXT NOT NULL, -- 20:00 or ''
    status   TEXT NOT NULL,
    url      TEXT NOT NULL,
    venue_id TEXT NOT NULL,
    venue    TEXT NOT NULL,
    city     TEXT NOT NULL,
    country  TEXT NOT NULL,
    lat      REAL, -- NULL: place not known
    lon      REAL,
    fetched  INTEGER NOT NULL, -- s since 1970
    PRIMARY KEY (source, artist, id)
) WITHOUT ROWID;

-- Catalogue: when a source was last asked for an artist, and whether it
-- answered.
CREATE TABLE concert_asked (
    source TEXT NOT NULL,
    artist TEXT NOT NULL,
    asked  INTEGER NOT NULL, -- s since 1970
    ok     INTEGER NOT NULL,
    PRIMARY KEY (source, artist)
) WITHOUT ROWID;

-- Catalogue: the ID Ticketmaster has for an artist, '' for none.
CREATE TABLE concert_attractions (
    artist     TEXT PRIMARY KEY,
    attraction TEXT NOT NULL,
    asked      INTEGER NOT NULL -- s since 1970
) WITHOUT ROWID;

-- Catalogue: where the places of MusicBrainz are, as events name them without.
CREATE TABLE concert_places (
    id    TEXT PRIMARY KEY,
    name  TEXT NOT NULL,
    city  TEXT NOT NULL,
    lat   REAL, -- NULL: MusicBrainz has no coordinates
    lon   REAL,
    asked INTEGER NOT NULL -- s since 1970
) WITHOUT ROWID;

-- Catalogue: when each source was last asked, and why that failed, or ''.
CREATE TABLE concert_sources (
    source  TEXT PRIMARY KEY,
    trouble TEXT NOT NULL,
    ran     INTEGER NOT NULL -- s since 1970
) WITHOUT ROWID;
