-- Catalogue: which audio files of the library were checked for damage, and
-- what was found (Z-02). A row counts only while the file still has this
-- size and time. No reference to files: an album read anew keeps its rows.
CREATE TABLE checked (
    folder  TEXT NOT NULL,
    name    TEXT NOT NULL,
    size    INTEGER NOT NULL,
    changed INTEGER NOT NULL, -- ns since 1970, as in files
    damage  TEXT NOT NULL,    -- "" when whole
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
CREATE INDEX checked_damaged ON checked(folder, name) WHERE damage <> '';
