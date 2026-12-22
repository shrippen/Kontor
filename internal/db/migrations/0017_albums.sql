-- Catalogue: a stored search keeps the albums the files of its folder
-- belong to when there are several (E-12). Searches made before keep their
-- rows, so open previews stay valid; '' means not known, they get the
-- albums when their folder is searched again.
ALTER TABLE matches ADD COLUMN albums TEXT NOT NULL DEFAULT '';
