-- Catalogue: subtitle and publisher of a book (#383). With said empty the next
-- scan reads each book of the shelves once more.
ALTER TABLE books ADD COLUMN subtitle TEXT NOT NULL DEFAULT '';
ALTER TABLE books ADD COLUMN publisher TEXT NOT NULL DEFAULT '';
UPDATE books SET said = '';
-- Record: without what its first file names, a waiting book counts as not read
-- (services/books, heard) and is read again. A draft of before has both fields
-- empty without the owner saying so: without the keys it takes what the files
-- have (repos, draftOf).
UPDATE waiting_books SET entry = json_remove(entry, '$.Files[0].Said'),
    draft = CASE draft WHEN '' THEN '' ELSE json_remove(draft, '$.Subtitle', '$.Publisher') END;
