-- Catalogue: folders that hold only what a move left behind (lyrics,
-- pictures), with how many files; the maintenance page lists them (S-04).
-- Each scan that ends well writes it anew.
CREATE TABLE leftovers (
    folder TEXT PRIMARY KEY,
    files  INTEGER NOT NULL
) WITHOUT ROWID;
