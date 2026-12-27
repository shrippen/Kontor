-- Catalogue: the files whose extension does not fit their content (#288),
-- written with the album.
CREATE TABLE misnamed (
    folder TEXT NOT NULL REFERENCES albums(folder) ON DELETE CASCADE,
    name   TEXT NOT NULL,
    format TEXT NOT NULL,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

-- A stored search keeps those of its folder. Searches made before keep their
-- rows; '' means not looked at.
ALTER TABLE matches ADD COLUMN misnamed TEXT NOT NULL DEFAULT '';

-- Catalogue: albums to read again although their files are as they were; what
-- was read by a wrong ending has no tags. A row goes when its album is stored
-- anew. The times of the files stay, so what was measured on them holds.
CREATE TABLE reread (
    folder TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE
) WITHOUT ROWID;

INSERT INTO reread SELECT folder FROM albums;

-- A healthy file with a wrong ending was kept as damaged ("alien"), and as its
-- size and time stay, nobody would check it again. Checks and searches that
-- say so are made anew.
DELETE FROM checked WHERE damage = 'alien';

UPDATE matches SET damaged = '' WHERE instr(CAST(damaged AS TEXT), '"What":"alien"') > 0;
