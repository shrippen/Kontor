-- Files of 2 GiB and more could not be read (#390), some without an error: a
-- WAV had no tags, an MP3 no length. The next scan reads what holds one again.

-- Catalogue
UPDATE books SET again = 1 WHERE id IN (SELECT book_id FROM book_files WHERE size >= 2147483648);

INSERT OR IGNORE INTO reread SELECT DISTINCT folder FROM files WHERE size >= 2147483648;

-- An original is read again if a time is another than was kept.
UPDATE original_files SET touched = 0 WHERE size >= 2147483648;

-- Record: only what the files say is read again; what the owner entered stays.
UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'))
WHERE EXISTS (SELECT 1 FROM json_each(waiting_books.entry, '$.Files') f WHERE f.value ->> 'Size' >= 2147483648);
