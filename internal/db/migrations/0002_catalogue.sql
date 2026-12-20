-- Phase 1: the catalogue holds every file now. It is rebuilt from the
-- files, so the old table goes; the next scan fills the new ones.
DROP TABLE albums;

-- Catalogue: rebuilt from the files at any time. A folder with audio files
-- is an album.
CREATE TABLE albums (
    folder        TEXT PRIMARY KEY,
    artist        TEXT NOT NULL,
    title         TEXT NOT NULL,
    comment       TEXT NOT NULL,
    year          INTEGER NOT NULL,
    original_year INTEGER NOT NULL,
    type          TEXT NOT NULL,
    label         TEXT NOT NULL,
    country       TEXT NOT NULL,
    genre         TEXT NOT NULL,
    release_id    TEXT NOT NULL,
    codec         TEXT NOT NULL,
    cover         TEXT NOT NULL,
    length_ms     INTEGER NOT NULL,
    tracks        INTEGER NOT NULL,
    expected      INTEGER NOT NULL,
    lyrics        INTEGER NOT NULL,
    problems      INTEGER NOT NULL
);
CREATE INDEX albums_name ON albums(artist, title);

-- Every file in an album folder, to notice changes from outside.
CREATE TABLE files (
    folder  TEXT NOT NULL REFERENCES albums(folder) ON DELETE CASCADE,
    name    TEXT NOT NULL,
    size    INTEGER NOT NULL,
    changed INTEGER NOT NULL, -- ns since 1970
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

CREATE TABLE tracks (
    id          INTEGER PRIMARY KEY,
    folder      TEXT NOT NULL REFERENCES albums(folder) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    disc        INTEGER NOT NULL,
    track       INTEGER NOT NULL,
    title       TEXT NOT NULL,
    artist      TEXT NOT NULL,
    length_ms   INTEGER NOT NULL,
    codec       TEXT NOT NULL,
    bitrate     INTEGER NOT NULL,
    sample_rate INTEGER NOT NULL,
    bit_depth   INTEGER NOT NULL,
    pictures    INTEGER NOT NULL,
    lyrics      INTEGER NOT NULL,
    problem     TEXT NOT NULL
);
CREATE INDEX tracks_folder ON tracks(folder, disc, track);

-- Apart from tracks, so lists need not read past the lyrics.
CREATE TABLE track_tags (
    track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
    tags     TEXT NOT NULL
);

-- Record: what only Kontor knows about an album or a track.
CREATE TABLE album_notes (
    folder TEXT PRIMARY KEY,
    added  INTEGER NOT NULL, -- s since 1970
    source TEXT NOT NULL     -- where its tags came from, e.g. "MusicBrainz"
) WITHOUT ROWID;
CREATE INDEX album_notes_added ON album_notes(added);

CREATE TABLE track_notes (
    folder       TEXT NOT NULL,
    name         TEXT NOT NULL,
    instrumental INTEGER NOT NULL,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
