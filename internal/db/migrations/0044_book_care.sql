-- Catalogue: what is wrong with the books on the shelf (G-07).
-- 1: desc.txt is not in UTF-8.
ALTER TABLE books ADD COLUMN desc_other INTEGER NOT NULL DEFAULT 0;
-- Nobody looked for that yet: the next scan reads these once more.
UPDATE books SET again = 1 WHERE id IN (SELECT book_id FROM book_files WHERE lower(name) = 'desc.txt');
