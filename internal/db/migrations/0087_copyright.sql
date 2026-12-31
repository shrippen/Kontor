-- Catalogue: COPYRIGHT may name the publisher (#425). With said empty the next
-- scan reads each book of the shelves once more.
UPDATE books SET said = '';
-- Record: a waiting book is read again too, as in 0086. Its draft stays: the
-- owner may have emptied the publisher.
UPDATE waiting_books SET entry = json_remove(entry, '$.Files[0].Said');
