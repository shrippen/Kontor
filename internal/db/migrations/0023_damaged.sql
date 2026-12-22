-- Catalogue: a stored search keeps which files of its folder are damaged
-- (E-13). Searches made before keep their rows, so open previews stay
-- valid; '' means not known, the next pass checks their files.
ALTER TABLE matches ADD COLUMN damaged TEXT NOT NULL DEFAULT '';
