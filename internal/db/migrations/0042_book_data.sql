-- Record: what Audible says of a book in the inbox (G-03), each JSON or ''.
-- All but what was taken can be asked again.
ALTER TABLE waiting_books ADD COLUMN search TEXT NOT NULL DEFAULT ''; -- model.BookSearch
ALTER TABLE waiting_books ADD COLUMN offer TEXT NOT NULL DEFAULT ''; -- model.Book, to choose fields from
ALTER TABLE waiting_books ADD COLUMN taken TEXT NOT NULL DEFAULT ''; -- the offer fields were taken from
