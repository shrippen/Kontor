-- Record: the audiobooks that wait in the inbox (G-01). All but the draft can
-- be read from the files again.
CREATE TABLE waiting_books (
    folder  TEXT PRIMARY KEY,         -- "auto/Audiobooks/Fog"
    library TEXT NOT NULL,            -- its name in kontor.yaml
    entry   TEXT NOT NULL,            -- JSON: what the files say of the book
    problem TEXT NOT NULL,            -- why it cannot be taken in, or ''
    draft   TEXT NOT NULL DEFAULT '', -- JSON: the book as the owner entered it, or ''
    work    TEXT NOT NULL DEFAULT '', -- the folder of the work folder its files are joined in, or ''
    plan    INTEGER NOT NULL DEFAULT 0 -- the change of its preview, or 0
) WITHOUT ROWID;

-- The files of a book are ordered by another rule now: read those with more
-- than one again.
UPDATE books SET again = 1 WHERE audio > 1;
