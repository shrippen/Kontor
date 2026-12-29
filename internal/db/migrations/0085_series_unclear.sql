-- Catalogue: whether the files of a book speak of several series or parts, so
-- that neither can be changed (#371). Which do was not kept: with said empty
-- the next scan reads each book once more.
ALTER TABLE books ADD COLUMN series_unclear INTEGER NOT NULL DEFAULT 0;
UPDATE books SET said = '';
