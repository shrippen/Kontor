-- Record: covers of Audible for books in the inbox (G-03): that of the offer
-- and that of the draft, by their address. They go with the book.
CREATE TABLE waiting_covers (
    folder  TEXT NOT NULL REFERENCES waiting_books(folder) ON DELETE CASCADE,
    address TEXT NOT NULL,
    picture BLOB NOT NULL, -- as Amazon has it: becomes cover.jpg
    thumb   BLOB NOT NULL, -- small, for the page
    PRIMARY KEY (folder, address)
);
-- model.BookChapters: those of Audible the owner took, or ''.
ALTER TABLE waiting_books ADD COLUMN chapters TEXT NOT NULL DEFAULT '';
