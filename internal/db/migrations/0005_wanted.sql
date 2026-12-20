-- Catalogue: the folder the path rules want for an album, where it differs
-- from the one it is in; the maintenance page proposes the move (L-09).
-- Each scan writes it anew, so a change of the rules shows after the next.
CREATE TABLE wanted (
    folder TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE,
    path   TEXT NOT NULL
) WITHOUT ROWID;
