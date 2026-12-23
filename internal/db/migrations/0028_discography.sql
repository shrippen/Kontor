-- Catalogue: the release groups of artists, asked from MusicBrainz again at
-- any time (L-06).
CREATE TABLE discography (
    artist_id TEXT NOT NULL,
    group_id  TEXT NOT NULL,
    title     TEXT NOT NULL,
    type      TEXT NOT NULL,
    secondary TEXT NOT NULL, -- JSON, e.g. ["Live"]
    date      TEXT NOT NULL, -- "2026", "2026-03", "2026-03-05" or ""
    PRIMARY KEY (artist_id, group_id)
) WITHOUT ROWID;

-- Catalogue: when each artist's release groups were last asked for.
CREATE TABLE discography_asked (
    artist_id TEXT PRIMARY KEY,
    asked     INTEGER NOT NULL -- s since 1970
) WITHOUT ROWID;
