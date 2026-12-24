-- Record: what taking a book of the inbox in by itself came to (G-06),
-- model.BookAuto or ''. It keeps Audible from being asked twice.
ALTER TABLE waiting_books ADD COLUMN auto TEXT NOT NULL DEFAULT '';
-- Which ASIN each file names was not kept: the next pass reads all once more.
UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'));
