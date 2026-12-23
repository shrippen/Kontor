-- Catalogue: m4b counts as music from here on. A folder is only read again
-- when a file in it changes: those with an m4b are read once more, so it
-- becomes a track. A stored search does not know the names of its files; it
-- is marked, and made again if its folder holds an m4b.
UPDATE files SET changed = 0 WHERE name LIKE '%.m4b';
ALTER TABLE matches ADD COLUMN before_m4b INTEGER NOT NULL DEFAULT 0;
UPDATE matches SET before_m4b = 1;
