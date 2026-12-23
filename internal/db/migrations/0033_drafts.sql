-- Record: what the owner wants to enter at MusicBrainz for an album of the
-- inbox (H-01), by the folder's name, which stays when it changes the lane.
CREATE TABLE drafts (
    name    TEXT PRIMARY KEY,
    draft   TEXT NOT NULL,             -- JSON, model.Draft
    read    INTEGER NOT NULL,          -- s since 1970, when the files were read
    known   TEXT NOT NULL DEFAULT '[]', -- JSON, the releases MusicBrainz has already
    checked INTEGER NOT NULL DEFAULT 0, -- s since 1970, when it was asked; 0: not for this draft
    files   INTEGER NOT NULL DEFAULT 0, -- what the folder held when it was read
    bytes   INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
