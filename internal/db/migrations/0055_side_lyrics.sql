-- Catalogue: the files of lyrics beside the tracks (A-15), read with the
-- album. The text is "" if it cannot be read.
CREATE TABLE side_lyrics (
    folder TEXT NOT NULL REFERENCES albums(folder) ON DELETE CASCADE,
    name   TEXT NOT NULL,
    text   TEXT NOT NULL,
    clear  INTEGER NOT NULL, -- every letter is known
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

-- The albums that have such files are read again by the next scan.
UPDATE files SET changed = 0 WHERE lower(name) LIKE '%.lrc' OR lower(name) LIKE '%.elrc'
    OR lower(name) LIKE '%.txt' OR lower(name) LIKE '%.srt' OR lower(name) LIKE '%.ttml'
    OR lower(name) LIKE '%.yaml' OR lower(name) LIKE '%.yml';
