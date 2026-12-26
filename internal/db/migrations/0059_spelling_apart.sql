-- Record: groups of spellings the owner says are different names (T-04).
-- names is the JSON list of them, sorted.
CREATE TABLE spelling_apart (
    kind  TEXT NOT NULL,
    names TEXT NOT NULL,
    PRIMARY KEY (kind, names)
) WITHOUT ROWID;
