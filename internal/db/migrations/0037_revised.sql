-- Catalogue: what MusicBrainz says otherwise than the files of an album, as
-- of the last time it was asked (Z-03). An album read anew is asked anew.
CREATE TABLE revised (
    folder  TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE,
    asked   INTEGER NOT NULL, -- when it was compared, s since 1970; 0: not yet, asking failed
    due     INTEGER NOT NULL, -- when to ask again
    changes TEXT NOT NULL     -- JSON, model.Revision; "[]" if nothing
) WITHOUT ROWID;

-- Record: differences the owner does not want to see, until they change.
CREATE TABLE revised_hidden (
    folder  TEXT PRIMARY KEY,
    changes TEXT NOT NULL -- as in revised
) WITHOUT ROWID;
