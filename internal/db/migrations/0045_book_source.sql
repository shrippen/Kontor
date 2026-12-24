-- Catalogue: where the author and the title of a book are from, "tags" or
-- "folder". "" is not known yet: the next scan reads these once more.
ALTER TABLE books ADD COLUMN author_from TEXT NOT NULL DEFAULT '';
ALTER TABLE books ADD COLUMN title_from TEXT NOT NULL DEFAULT '';
