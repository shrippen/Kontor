-- Catalogue: where the sound of each lossless audio file of the library stops
-- in the highs, measured with ffmpeg in the quiet hours (Z-10). A measure
-- counts only while the file still has this size and time. hz 0: not told.
CREATE TABLE cutoffs (
    folder  TEXT NOT NULL,
    name    TEXT NOT NULL,
    size    INTEGER NOT NULL,
    changed INTEGER NOT NULL, -- ns since 1970, as in files
    hz      INTEGER NOT NULL, -- the steepest fall
    drop_db REAL NOT NULL,    -- how far the level falls there
    rest_db REAL NOT NULL,    -- the loudest band above, against the one below
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

-- Record: albums the owner does not want to be told of as made from lossy files,
-- until their files measure differently.
CREATE TABLE fake_hidden (
    folder   TEXT PRIMARY KEY,
    measured TEXT NOT NULL -- the measures of its files, sorted
) WITHOUT ROWID;
