-- Catalogue: the release of MusicBrainz an album is compared with (T-02),
-- as of when the owner asked. Gone once taken; asking again brings it back.
CREATE TABLE compared (
    folder    TEXT PRIMARY KEY,
    release   TEXT NOT NULL, -- JSON, model.Release
    asked     INTEGER NOT NULL, -- s since 1970
    change_id INTEGER NOT NULL DEFAULT 0 -- the preview made of it
) WITHOUT ROWID;
