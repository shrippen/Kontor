-- Files of 2 GiB and more could not be read (#390), though they are well: the
-- next scan reads the books and albums that hold one again.

-- Catalogue
UPDATE books SET again = 1 WHERE id IN (SELECT book_id FROM book_files WHERE size >= 2147483648 AND problem <> '');

INSERT OR IGNORE INTO reread SELECT DISTINCT folder FROM files WHERE size >= 2147483648;

-- Record: only what the files say is read again; what the owner entered stays.
UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'))
WHERE EXISTS (SELECT 1 FROM json_each(waiting_books.entry, '$.Files') f
    WHERE f.value ->> 'Size' >= 2147483648 AND f.value ->> 'Problem' <> '');
