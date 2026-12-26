-- Catalogue: what the last search found for a track, until it is written or
-- searched again (Y-01). The sources are asked again if it is lost. A find
-- is for what was asked: with other tags behind the file it is of the past.
CREATE TABLE lyric_finds (
    folder TEXT NOT NULL,
    name   TEXT NOT NULL,    -- of the track
    source TEXT NOT NULL,    -- "": no source has lyrics
    text   TEXT NOT NULL,
    sure   INTEGER NOT NULL, -- length and album fit
    album  TEXT NOT NULL,    -- as the source names it, "" if it does not
    length INTEGER NOT NULL, -- ms, 0 if the source does not say
    failed TEXT NOT NULL,    -- sources that did not answer, "a, b"
    asked_artist TEXT NOT NULL,
    asked_title  TEXT NOT NULL,
    asked_album  TEXT NOT NULL,
    asked_length INTEGER NOT NULL, -- ms
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
