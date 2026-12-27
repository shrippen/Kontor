-- Catalogue: the files whose extension does not fit their content (#288),
-- written with the album.
CREATE TABLE misnamed (
    folder TEXT NOT NULL REFERENCES albums(folder) ON DELETE CASCADE,
    name   TEXT NOT NULL,
    format TEXT NOT NULL,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

-- A stored search keeps those of its folder. Searches made before keep their
-- rows; '' means none known.
ALTER TABLE matches ADD COLUMN misnamed TEXT NOT NULL DEFAULT '';

-- Every album is read again by the next scan: what was read by a wrong
-- ending has no tags.
UPDATE files SET changed = 0 WHERE EXISTS (SELECT 1 FROM tracks t WHERE t.folder = files.folder AND t.name = files.name);
