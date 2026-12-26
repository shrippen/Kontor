-- Record: fields of an album that nothing from MusicBrainz may write (T-03).
-- release_id is that of the album, so they follow it to another folder.
CREATE TABLE kept_fields (
    folder     TEXT NOT NULL,
    tag        TEXT NOT NULL,
    release_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (folder, tag)
) WITHOUT ROWID;
