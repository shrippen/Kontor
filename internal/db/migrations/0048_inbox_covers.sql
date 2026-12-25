-- Record: the small cover of each folder of the music in the inbox (#184),
-- and what the folder held when it was read, so that only a changed one is
-- read again. color '' and no thumb: it has no picture. stand_in 1: a
-- better picture could not be read, it is tried again.
CREATE TABLE inbox_covers (
    folder  TEXT PRIMARY KEY,
    changed INTEGER NOT NULL,
    files   INTEGER NOT NULL,
    bytes   INTEGER NOT NULL,
    color   TEXT NOT NULL,
    sum     TEXT NOT NULL, -- of thumb: names it in its address
    thumb   BLOB,
    stand_in INTEGER NOT NULL DEFAULT 0
);
