-- Catalogue: the files that were measured and cannot get a loudness (Z-04):
-- silent, or unreadable for ffmpeg. It counts only while the file still has
-- this size and time.
CREATE TABLE no_loudness (
    folder  TEXT NOT NULL,
    name    TEXT NOT NULL,
    size    INTEGER NOT NULL,
    changed INTEGER NOT NULL, -- ns since 1970, as in files
    why     TEXT NOT NULL,    -- silent, unread
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
